package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"

	"github.com/racherom/ai-dev-platform/services/control/internal/runloop"
)

// dialTimeout bounds the TCP connect and SSH handshake of one git call.
const dialTimeout = 30 * time.Second

// ErrSSHKey reports a private key control cannot use.
var ErrSSHKey = errors.New("ssh key")

// ParseKey reads an unencrypted ed25519 or RSA private key. A key with a passphrase, or of
// another type, is refused.
func ParseKey(pem []byte) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(pem)
	if err != nil {
		if _, ok := errors.AsType[*ssh.PassphraseMissingError](err); ok {
			return nil, fmt.Errorf("%w: the key has a passphrase; give an unencrypted key", ErrSSHKey)
		}
		return nil, fmt.Errorf("%w: not a private key in OpenSSH or PEM form", ErrSSHKey)
	}
	switch t := signer.PublicKey().Type(); t {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoRSA:
		return signer, nil
	default:
		return nil, fmt.Errorf("%w: type %s; want ed25519 or RSA", ErrSSHKey, t)
	}
}

// HostKeys parses GitHub's /meta ssh_keys lines ("<type> <base64>") into public keys.
func HostKeys(lines []string) ([]ssh.PublicKey, error) {
	keys := make([]ssh.PublicKey, 0, len(lines))
	for _, line := range lines {
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("parse a /meta ssh key: %w", err)
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, errors.New("no ssh host key to trust")
	}
	return keys, nil
}

// hostKeyAlgorithms lists the signature algorithms for the given host keys, so the client offers
// only the types GitHub's /meta names. An RSA key signs with SHA-2 only.
func hostKeyAlgorithms(keys []ssh.PublicKey) []string {
	var algos []string
	for _, k := range keys {
		names := []string{k.Type()}
		if k.Type() == ssh.KeyAlgoRSA {
			names = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
		}
		for _, n := range names {
			if !slices.Contains(algos, n) {
				algos = append(algos, n)
			}
		}
	}
	return algos
}

// keyAuth is a go-git SSH auth method for one git call. It trusts only the given host keys and
// records how far the handshake got, so a failure can be told apart as data: a host key mismatch,
// an auth failure (the host key passed), or a network problem (it never got there).
type keyAuth struct {
	signer   ssh.Signer
	hostKeys []ssh.PublicKey

	hostKeyOK atomic.Bool
	mismatch  atomic.Bool
}

var _ gitssh.AuthMethod = (*keyAuth)(nil)

func newKeyAuth(signer ssh.Signer, hostKeys []ssh.PublicKey) *keyAuth {
	return &keyAuth{signer: signer, hostKeys: hostKeys}
}

// Name implements transport.AuthMethod.
func (*keyAuth) Name() string { return gitssh.PublicKeysName }

// String implements transport.AuthMethod; it never shows the key.
func (*keyAuth) String() string { return "user: git, name: " + gitssh.PublicKeysName }

// ClientConfig implements gitssh.AuthMethod.
func (a *keyAuth) ClientConfig() (*ssh.ClientConfig, error) {
	return &ssh.ClientConfig{
		User:              "git",
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(a.signer)},
		HostKeyCallback:   a.checkHostKey,
		HostKeyAlgorithms: hostKeyAlgorithms(a.hostKeys),
		Timeout:           dialTimeout,
	}, nil
}

func (a *keyAuth) checkHostKey(_ string, _ net.Addr, key ssh.PublicKey) error {
	got := key.Marshal()
	for _, k := range a.hostKeys {
		if bytes.Equal(k.Marshal(), got) {
			a.hostKeyOK.Store(true)
			return nil
		}
	}
	a.mismatch.Store(true)
	return runloop.ErrHostKeyMismatch
}

// classify sorts a failed git call over SSH: a host key mismatch wraps runloop.ErrHostKeyMismatch,
// a refusal after the host key passed (auth failed, repo not found or not allowed) wraps
// runloop.ErrBadValue, and anything else stays a plain error to retry. A nil a (a file:// URL)
// returns err as it is.
func (a *keyAuth) classify(err error) error {
	switch {
	case a == nil: // a file:// URL: no SSH, nothing to sort
		return err
	case a.mismatch.Load():
		return fmt.Errorf("%w: %w", runloop.ErrHostKeyMismatch, err)
	case a.hostKeyOK.Load() && refused(err):
		return fmt.Errorf("%w: %w", runloop.ErrBadValue, err)
	}
	return err
}

// refused reports a server that answered and said no. x/crypto names its auth failure only in
// text, so this one check reads it; go-git's own refusals are sentinels.
func refused(err error) bool {
	return errors.Is(err, errRepoNotFound) || errors.Is(err, errAuthRequired) || errors.Is(err, errAuthFailed) ||
		strings.Contains(err.Error(), "ssh: unable to authenticate")
}
