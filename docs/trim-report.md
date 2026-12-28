# Trim Report

Metrics use `make cli` (`CGO_ENABLED=0 go build -tags "packedassets grpcnotrace"
-trimpath -ldflags="-s -w -X main.version=…"`), darwin/arm64, Go 1.27.5.
`packedassets` embeds the Web UI as a zip built by `make assets-pack`.
Runtime memory is the RSS of a fresh `magpie serve` on loopback with isolated
XDG dirs, 3 seconds after start.

## Before / after

| Metric | Baseline (pre-trim `main`) | After trim | Change |
| --- | --- | --- | --- |
| Binary size (`make cli`) | 101,318,354 bytes (~96.6 MiB) | 62,413,250 bytes (~59.5 MiB) | -38,905,104 bytes (-38.4%) |
| Runtime RSS (`magpie serve`, 3 s) | 82,560 KB | 53,824 KB | -28,736 KB (-34.8%) |
| Non-test Go LOC (`internal/`) | 781,785 | 519,646 | -262,139 (-33.5%) |
| Non-test Go files (`internal/`) | 2,500 | 1,741 | -759 (-30.4%) |
| `internal/` packages | 117 | 90 | -27 (-23.1%) |

The first trim pass measured 71,795,906 bytes with the UI tree embedded raw.
Packing the UI assets as a zip and dropping the two redaction demo videos
(3.24 MB) removed another 9,382,656 bytes. `go mod tidy` also dropped unused
requires from `go.mod`.

## Removed modules and surfaces

### Deleted packages

`internal/agent`, `agentplug`, `artifact`, `autostart`, `backup`,
`ccswitchlink`, `claudetui`, `conptypair`, `davsync`, `desktopiso`,
`fasttools`, `gatewaymode`, `groupshare`, `library`, `libshare`, `mcpauth`,
`profile`, `settingsmcp`, `shortcut`, `skillscan`, `stats`, `tui`,
`tuidrive`, `tuihelper`, `tuitools`, `tune`, `webview2env`.

`internal/update` was reduced to version/lifecycle helpers; `internal/cli`,
`internal/gui`, `internal/provider`, `internal/settings`,
`internal/settingsapi`, `internal/uninstall` and `internal/sessions` were
trimmed of the removed surfaces.

### Removed features

- Ads and tracking: partner listings, partner plugin seats, click
  redirects, sponsor content, telemetry (`internal/stats`, PostHog), partner
  icon fetching.
- Desktop form factor: Wails tray/window app, autostart, shortcut, desktop
  isolation, WebView2 environment, desktop handover.
- Library and Artifacts: markets, sharing (`groupshare`, `libshare`), skill
  router, MCP router, fast tools, built-in library/sessions plugins,
  Library artifacts and prompts.
- Sharing and sync: Remote magpie, LAN sharing, backup/restore,
  WebDAV/S3/GitHub/Azure sync, gateway conversations UI.
- TUI and TUI driving (`internal/tui`, `tuihelper`, `tuidrive`,
  `tuitools`).
- Agent wiring: agent detection/config rewriting, Agents page, Profiles,
  agent version updates/installation, WSL wiring, Claude Desktop launcher,
  agent-specific CLI commands and JS modules.
- Sessions page/replay, subscription account discovery (reading agents'
  sign-ins), Claude subscription bridge.
- Self-update: `magpie update`, update channels/mirror/webhook/skip,
  release notes, updater state, attestation, CLI launcher companion,
  serve-follow reexec, update UI rows and routes.
- Repository periphery: `site/`, upstream install scripts, yetone release
  and image workflows, old docs/subsystems, old screenshots, stale
  Playwright UI tests (2,133 files).

### Retained

Gateway (OpenAI Chat/Responses, Anthropic Messages, Gemini), providers and
accounts (API keys + magpie's own subscription sign-in), plugin runtime
(npm/Bun) and read-only Discover catalog, routing/fallback/routing groups,
usage/cost/budgets/OTLP/alerts, privacy masking, Memory, web search and
`web_fetch` MCP, image/video tools, browser extension, CLI and browser Web
UI, gateway keys as local auth, Omarchy theme, keep-awake, Docker/Termux
builds.

## Notes and caveats

- Agent session-file reading is off in this fork, so Usage request-content
  detail, Context-tab session data and session titles that depended on agent
  session files are no longer populated. Session parsing code remains in
  `internal/sessions` for gateway recording/aggregation.
- Removed-feature tests were deleted; stale tests from earlier units were
  fixed or removed. The full `internal/gateway` suite is CPU-heavy and was
  not rerun in full after the last unit; targeted packages (cli, gui,
  usage, provider, plugin, settings, settingsapi, sessions, otlp, redact,
  masking, browsermcp, imagemcp, middleware, memory, access, usageapi) and
  `go vet ./...` passed.
- `magpie web` browser smoke (8 pages + 8 settings tabs) showed no console
  errors after the final trim, including the packed-assets build.
- The redaction demo ships only its poster images; the two `.webm` takes were
  removed, so the demo runs on the frame clock without fetching a video.
