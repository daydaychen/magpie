# Notes for coding agents

This repository is a gateway-only fork of magpie. Before changing code, read
`docs/reference.md` for the retained surfaces and `docs/trim-report.md` for what
was removed.

## Scope

- Keep the local gateway (OpenAI Chat/Responses, Anthropic Messages, Gemini),
  providers/accounts, plugin runtime and Discover, routing groups, usage/cost/
  budgets/OTLP/alerts, privacy masking, Memory, web search, image/video tools,
  browser Web UI, CLI, and non-desktop extras.
- Do not reintroduce agent config reading/writing, desktop app, TUI, Library,
  Artifacts, Sessions page, sync/sharing, subscription account discovery,
  Claude subscription bridge, or self-update.
- Magpie must not read or write agent config files.

## Code standards

- Keep changes consistent with the surrounding code and comments.
- Run `gofmt`, `go vet ./...`, and targeted `go test` for touched packages.
  The `internal/gateway` suite is large and CPU-heavy; run it sparingly.
- `make cli` builds the CGO-disabled binary used for size/memory measurements.
