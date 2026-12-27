# Trim Report

Metrics are measured on the fork's pre-trim `main` baseline and after the trim, using the same build path.

## Baseline (pre-trim)

- Build: `make cli` (`CGO_ENABLED=0 go build -tags "nogui grpcnotrace" -trimpath -ldflags="-s -w -X main.version=…"`)
- Platform: darwin/arm64, Go 1.27.5
- Binary size: 101,318,354 bytes (~96.6 MiB)
- Runtime memory: 82,560 KB RSS (fresh `magpie serve` on 127.0.0.1:3525, 3 s after start, isolated XDG dirs)
- Non-test Go: 781,785 lines across 2,500 files in 117 `internal/` packages
