"""Drives `task setup` on a pseudo terminal, the way a person would (spec 0003, AC-2). CI only.

Usage: prompt-check.py <answers file> <transcript file>

The answers file holds one answer per line. The script waits for each prompt before it types the
next answer, so the terminal's echo setting at that moment decides what shows. It writes all the
terminal showed to the transcript file and exits with setup's exit code. With an empty answers
file it types nothing; a prompt then makes setup wait, so the script stops it after 60 seconds.
"""

import os
import pty
import select
import sys
import time

PROMPT_END = b": "


def main() -> int:
    answers_path, transcript_path = sys.argv[1], sys.argv[2]
    with open(answers_path, "rb") as f:
        answers = [line.rstrip(b"\n") for line in f]

    pid, fd = pty.fork()
    if pid == 0:
        os.execvp("task", ["task", "setup"])

    shown = b""
    typed = 0
    pending = b""
    deadline = time.monotonic() + 60
    status = None
    while time.monotonic() < deadline:
        ready, _, _ = select.select([fd], [], [], 0.2)
        if ready:
            try:
                chunk = os.read(fd, 4096)
            except OSError:
                chunk = b""
            if not chunk:
                break
            shown += chunk
            pending += chunk
            # a prompt ends with ": " and no newline after it
            if pending.endswith(PROMPT_END) and typed < len(answers):
                time.sleep(0.2)  # let read -s turn echo off first
                os.write(fd, answers[typed] + b"\n")
                typed += 1
                pending = b""
            elif b"\n" in pending:
                pending = pending.rsplit(b"\n", 1)[1]
    else:
        os.kill(pid, 9)
        shown += b"\n[prompt-check: stopped after 60 seconds]\n"

    _, status = os.waitpid(pid, 0)
    with open(transcript_path, "wb") as f:
        f.write(shown)
    return os.waitstatus_to_exitcode(status) if os.WIFEXITED(status) else 1


if __name__ == "__main__":
    sys.exit(main())
