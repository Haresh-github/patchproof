# Development Guidelines

- The project is primarily written in Go.
- Prefer the Go standard library.
- Implement one small milestone at a time.
- Add tests for new functionality.
- Run `gofmt`, `go vet`, `go test`, and `go build` after changes.
- Do not introduce infrastructure that is outside the current milestone.
- The local history archive (`internal/history`) and dashboard (`internal/dashboard`, `web/dashboard`) are stdlib-only (`net/http`, `embed`), loopback-only, read-only, and disabled unless explicitly enabled via `--history-dir`/`dashboard`; do not add frameworks, CDNs, a Node build step, or non-loopback network exposure to these packages.
