module github.com/racherom/ai-dev-platform/services/runner

go 1.26.8

toolchain go1.27.4

require (
	github.com/racherom/modular-platform/sdk v0.0.0-20261120145312-1eea5a896d43
	sigs.k8s.io/yaml v1.6.0
)

require github.com/google/go-cmp v0.7.0 // indirect

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-jose/go-jose/v4 v4.1.7 // indirect
	github.com/klauspost/compress v1.20.4 // indirect
	github.com/moby/moby/client v0.6.2 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.72.0 // indirect
	go.opentelemetry.io/otel/trace v1.47.0 // indirect
	go.yaml.in/yaml/v2 v2.4.4 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/time v0.16.0 // indirect
)

tool github.com/racherom/modular-platform/sdk/cmd/sdkgen
