---
title: Gateway-Only Fork Trim - Plan
type: refactor
date: 2026-12-28
topic: gateway-only-fork-trim
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

## Goal Capsule

- **Objective:** A slim magpie fork that is only a local AI gateway: agents reach it through OpenAI/Anthropic/Gemini base URLs, it keeps magpie's plugin-based provider breadth, and it carries no ads, tracking, or unused subsystems. The result is quantified in a trim report (binary size, runtime memory, and related metrics).
- **Means:** Block-by-block removal in dependency order, keeping the build and related tests green at every step (session-settled: user-directed — chosen over whitelist rebuild: keeps each step verifiable and revertible).
- **Product authority:** This plan is the sole authority for the fork's product scope. The removals and retained capabilities below define the fork; other work is not active scope.
- **Execution profile:** code, one pull request, one branch.
- **Stop conditions:** Build or tests cannot be restored after a unit; a retained capability (R10-R15) loses a required endpoint or provider path; a settled decision is invalidated.
- **Finisher:** `lfg` completes implementation, simplification, review, PR, CI watch, and the trim report.
- **Open blockers:** None.

## Product Contract

### Summary

A standalone local gateway fork of magpie that keeps the gateway, providers and accounts, the plugin runtime with its online Discover catalog, routing groups, usage and budget, privacy masking, memory, search and image tools, the browser Web UI, and the CLI. Agents connect by base URL only; magpie never edits agent configuration. Ads, tracking, and the remaining subsystems are removed, and the repository periphery is trimmed with rewritten docs.

### Problem Frame

The user runs axonhub day to day and it already covers most gateway needs. What axonhub does not match is magpie's breadth of provider coverage through its plugin mechanism. Magpie itself is a grab bag: ads, tracking, a desktop app, agent config rewriting, a library market, sharing and sync, a TUI, and dozens of subsystems the user does not use. Carrying all of that makes the project expensive to maintain and audit, so the fork should keep only the provider/gateway value and drop the rest.

### Requirements

**Removed surfaces**

- R1. Remove ads and tracking: the paid Partners section of the add-provider sheet, partner plugin seats in Plugins Discover, sponsor content in the README and site, `usemagpie.ai/go` click redirects, the daily usage telemetry, and partner/sponsor icon fetching.
- R2. Remove Library and Artifacts, including their markets, sharing (groupshare/libshare), the skill router, the MCP router, and fast tools.
- R3. Remove the desktop form factor (tray and window app); keep the browser Web UI and the CLI as management entry points.
- R4. Remove sharing and sync: Remote magpie, the LAN sharing UI, backup, and WebDAV/S3/GitHub sync. Gateway keys stay as the local authentication for the admin API, non-loopback binding such as Docker, and the browser extension.
- R5. Remove the TUI and TUI driving.
- R6. Remove all agent wiring: agent detection and config rewriting, the Agents page, Profiles, agent version updates and installation, WSL wiring, and the Claude Desktop launcher. Magpie must not read or write any agent config file.
- R7. Remove the Sessions page and conversation replay, subscription account discovery (reading agents' sign-ins), and the Claude subscription bridge.
- R8. Remove magpie self-update; keep plugin npm updates.
- R9. Remove desktop-only extras such as autostart and the menu bar.

**Retained product**

- R10. Keep the local gateway: OpenAI Chat/Responses, Anthropic Messages, and Gemini endpoints, with routing, fallback, and routing groups.
- R11. Keep providers and accounts: API-key providers, magpie's own subscription sign-in, account rotation and quota, and the model catalog.
- R12. Keep the plugin runtime (npm/Bun) and the Plugins Discover online catalog, including its read-only list, description, and icon endpoints on usemagpie.ai.
- R13. Keep usage and cost (tokens, cost, quota, bills, context stats, budget, OTLP export, alerts), privacy masking, Memory, Web search with `web_fetch` MCP, image/video tools, and the browser extension.
- R14. Keep the CLI and browser Web UI (served by the gateway with its JSON API), plus non-desktop extras such as the Omarchy theme, keep-awake, and Docker/Termux builds.
- R15. Expose Memory, Web search, and image tools only through the gateway's MCP/API endpoints; users configure their agents to point at them.

**Fork periphery and verification**

- R16. Trim the repository periphery: delete `site/`, the usemagpie.ai install script and auto-download logic, and the yetone release and image pipelines; keep basic CI; rewrite a slim README without sponsor rows and slim the docs.
- R17. Execute the trim block by block in dependency order: the project stays compilable and related tests pass after each block, and each block remains a separate revertible commit within the single pull request.
- R18. Deliver a trim report that includes before/after metrics such as binary size and runtime memory, plus the list of removed modules.

### Key Decisions

- **Standalone local gateway serving agents directly** (session-settled: user-directed — chosen over a provider-plugin layer that only feeds axonhub: the user wants the fork to serve agents itself). Governs R10, R15.
- **Gateway only, no agent config tampering** (session-settled: user-directed — chosen over keeping agent wiring: the fork must not modify agent config files). Governs R6, R15.
- **Keep the plugin Discover online catalog** (session-settled: user-directed — chosen over removing the online market: provider coverage breadth is the fork's reason to exist). Governs R12.
- **Drop subscription account discovery and the Claude subscription bridge** (session-settled: user-directed — chosen over keeping subscription-from-agent capabilities: the fork does not touch agents). Governs R7, R11.
- **Remove self-update** (session-settled: user-directed — chosen over a notify-only update check: a fork must not be replaced by upstream releases). Governs R8.
- **Trim the whole repository periphery** (session-settled: user-directed — chosen over keeping site and release pipelines: a personal fork does not need upstream marketing or release channels). Governs R16.
- **Block-by-block removal in dependency order** (session-settled: user-directed — chosen over whitelist rebuild: each step stays verifiable). Governs R17.

### Success Criteria

- None of the removed modules remain in code, GUI pages, CLI commands, tests, or docs, and the build and tests pass.
- An agent can talk to the fork through its OpenAI, Anthropic, or Gemini base URL using the retained providers, accounts, and plugins, without magpie touching agent config.
- The trim report shows measurable reductions from the pre-trim baseline in binary size and runtime memory, with before/after numbers.
- The trim report is delivered with the removed-module list and the metrics above.

### Scope Boundaries

- Deferred for later: pointing Discover at a self-hosted plugin catalog, and publishing to a fork-owned release source.
- Outside this product's identity: being an all-in-one agent manager, library market, desktop app, or sync/sharing hub.
- Behavior of retained modules is not redesigned beyond what severing removed couplings requires.
- The plugin Discover read-only endpoints on usemagpie.ai remain a runtime dependency; only their partner/sponsor and tracking uses are removed.

### Dependencies / Assumptions

- The usemagpie.ai read-only plugin catalog endpoints (plugin list, description, icon) stay available; if they disappear, Discover degrades without blocking the core gateway.
- Magpie's own subscription sign-in remains independent of reading agent sign-in files.
- The pre-trim baseline for the report is measured on the fork's current `main` before changes land.
- Privacy masking's `pf-serve` runtime downloads its sha256-pinned binary from the upstream `yetone/magpie` `pf-v5` release asset; the fork keeps `native/privacy-filter/` and the `privacy-filter.yml` build workflow so the component can still be built, and accepts the upstream asset dependency.

## Planning Contract

Product Contract preservation: changed: R4, R17 — R4 keeps gateway keys as local auth for retained admin API, Docker/non-loopback binding, and the browser extension after review found removing them would break retained surfaces; R17 reworded to separate revertible commits inside the single pull request, matching KTD8.

### Key Technical Decisions

- KTD1. The desktop cut uses the existing `nogui` seam: delete every `//go:build !nogui` Wails file and desktop-only package, remove the `nogui` constraint from surviving fallback files (`internal/gui/filedrag_other.go`, `internal/fonts/fonts_other.go`), rewrite the CLI's `hasGUI`/`runWindow`/`runPanel` dispatch when `internal/cli/gui_off.go` goes, then drop the `nogui` tag so the browser Web UI and CLI are always built and `wails` leaves `go.mod` (Governs R3, R9).
- KTD2. The read-only plugin catalog and generic icon proxy stay; only the partner feed, partner click events, sponsor content, and the daily stats/telemetry package are removed (Governs R1, R12).
- KTD3. `internal/update` is stripped to the API derived from every retained importer rather than deleted wholesale: version helpers (`Newer`, `Released`, `Alive`), OS helpers (`ShellQuote`, `AsAdmin`, `ErrCanceled`, `Program`), and the lifecycle helpers retained GUI/CLI/uninstall code still calls (`Executable`, `Reexec`, `Relaunch`, `GUI`, `AwaitPredecessor`, `Packaged`, `Writable`, `CanElevate`, `ComEnv`, `EnsureCompanion`, `ForgetInstallDir`) (Governs R8).
- KTD4. Gateway couplings are severed by deleting removed-feature route/handler files and their registrations while keeping the request pipeline; removed feature packages are deleted, not hidden behind flags (Governs R2, R4, R5, R7, R17).
- KTD5. Usage attribution and routing keep the internal session aggregation needed by the gateway and `usage`; only the Sessions page, replay, and terminal-reopen surfaces are removed (Governs R7, R13).
- KTD6. Magpie's own subscription sign-in flows stay; only reading agents' sign-in files (account discovery) and the Claude subscription bridge are removed (Governs R7, R11).
- KTD7. Metrics use one build path for both sides: `make cli` (`-trimpath`, `grpcnotrace`, `CGO_ENABLED=0`) for binary size, and resident memory of a freshly started `magpie serve` after warm-up for runtime memory (Governs R18).
- KTD8. The trim ships as one pull request, built block by block with the build and tests green after each block; no per-block PRs (Governs R17).

### Assumptions

- `provider` and `gateway` can drop `claudecode`/`claudetui`/`claudeseal`/`codexcat` usages tied to discovery and the bridge while keeping their own sign-in and translation paths; implementation confirms each import before deleting.
- Existing test suites in retained packages remain valid after removed-feature tests are deleted; only tests that asserted removed behavior are removed or rewritten.
- The Docker and Termux build paths can build without the `nogui` tag once the desktop files are gone.

## Implementation Units

| U-ID | Title | Files touched | Depends on |
| --- | --- | --- | --- |
| U1 | Capture baseline metrics and inventory | docs/trim-report.md, scratch metrics | none |
| U2 | Remove repository periphery | site/, .github/workflows/, Makefile, install scripts | U1 |
| U3 | Remove ads, click tracking, telemetry | internal/provider, internal/stats, internal/gui, README.md | U1 |
| U4 | Remove desktop form factor | internal/gui, internal/cli, build/, go.mod, Makefile | U1 |
| U5 | Remove Library and Artifacts | internal/library, internal/artifact, internal/gui, internal/cli, internal/gateway | U3, U4 |
| U6 | Remove sharing, sync, Remote magpie | internal/davsync, internal/backup, internal/upstream, internal/gui, internal/cli | U4, U5 |
| U7 | Remove TUI and TUI driving | internal/tui, internal/tuihelper, internal/tuidrive, internal/cli | U4 |
| U8 | Remove Sessions UI, discovery, Claude bridge | internal/gui, internal/gateway, internal/provider, internal/sessions | U3, U5 |
| U9 | Remove agent wiring and Profiles | internal/agent, internal/agentplug, internal/profile, internal/fasttools, internal/uninstall, internal/cli, internal/gui | U5, U6, U7, U8 |
| U10 | Remove self-update, keep helpers | internal/update, internal/cli, internal/gui, internal/provider, internal/plugin | U9 |
| U11 | Rewrite docs and write trim report | README.md, docs/, AGENTS.md, docs/trim-report.md | U2-U10 |

### U1. Capture baseline metrics and inventory

- **Goal:** Record the pre-trim baseline so the report has before/after numbers.
- **Requirements:** R18.
- **Dependencies:** none.
- **Files:** `docs/trim-report.md` (new), scratch output under the session temp dir.
- **Approach:** Build `magpie` with `make cli` before any change and record its size; start `magpie serve` with an empty config, wait for the gateway to listen, and record the process RSS; record package and non-test Go LOC totals and the list of internal packages. Note the exact commands and platform used (KTD7).
- **Test expectation:** none -- measurement-only unit.
- **Verification:** Baseline numbers exist for binary size, RSS, package count, and LOC, with the build command named.

### U2. Remove repository periphery

- **Goal:** Delete upstream marketing, install, and release scaffolding.
- **Requirements:** R16.
- **Dependencies:** U1.
- **Files:** `site/`, `.github/workflows/` (release, channels, docker-daily, docker-stable, docker, notes-mirror, ui-preview), `.github/workflows/test.yml`, `Makefile`, `Dockerfile` if it references install/release, install scripts, `README.md` install lines.
- **Approach:** Delete `site/` and the release/channel/image workflows while keeping `test.yml` and `privacy-filter.yml` (it builds the retained privacy-filter component); update `test.yml` to replace `make release-cli` with a direct `go build -tags grpcnotrace -trimpath`, drop the site/installer tests, and drop Windows steps targeting deleted packages (`internal/library`, `internal/agent`, `internal/shortcut`, and update install tests); delete the install script and auto-download logic; remove Makefile targets that build desktop bundles, launcher shims, or publish to `yetone`/`ghcr.io/yetone`; keep build, cli, test, test-ui, and clean targets (desktop removal lands in U4).
- **Test expectation:** none -- repository configuration and content removal; the build is verified after U4.
- **Verification:** No workflow or Makefile target references `usemagpie.ai`, `yetone/magpie-releases`, or `ghcr.io/yetone`; `site/` is absent; `test.yml` references no deleted target or package.

### U3. Remove ads, click tracking, and telemetry

- **Goal:** Strip paid listings, click redirects, sponsor content, and daily telemetry.
- **Requirements:** R1.
- **Dependencies:** U1.
- **Files:** `internal/provider/partners.go`, `internal/provider/partner_events.go`, `internal/provider/presets.go`, `internal/stats/`, `internal/iconproxy/` (partner uses only), `internal/gui/assets/app.js`, `internal/gui/assets/pluginpartners.js`, `internal/gui/assets/plugins.js`, `internal/gui/providers.go`, `internal/cli/web_cli.go`, `internal/cli/providers_cli.go`, `README.md`, `README.zh-CN.md`.
- **Approach:** Delete the partner feed and click-counting code; remove the Partners section from the add sheet and partner plugin seats from Discover; remove `usemagpie.ai/go` link rewriting; remove the stats/telemetry package and its `Run` calls; delete sponsor rows from both READMEs. Keep the read-only plugin catalog endpoints and generic icon proxy (KTD2).
- **Test scenarios:**
  - Add-sheet provider data contains no partner-kind entries after partner removal.
  - Plugin Discover still lists catalog plugins from the read-only endpoint and shows no partner seat.
  - No code path posts to PostHog or `/api/plugins/report`; `DO_NOT_TRACK` behavior tests are removed with the package.
  - Preset URLs no longer rewrite through `usemagpie.ai/go`.
- **Verification:** `go test ./internal/provider ./internal/gui ./internal/plugin` passes; README contains no sponsor links.

### U4. Remove desktop form factor

- **Goal:** Remove the Wails tray/window app and desktop-only extras.
- **Requirements:** R3, R9.
- **Dependencies:** U1.
- **Files:** `internal/gui/` (`!nogui` files: `app.go`, `mainwindow*.go`, tray/panel/window files, `fonts_desktop.go`, `webviewmend_app.go`), `internal/gui/filedrag_other.go`, `internal/fonts/fonts_other.go`, `internal/cli/gui_on.go`, `internal/cli/gui_off.go`, `internal/cli/main.go`, `internal/cli/` app/tray/panel/autostart commands, `internal/autostart/`, `internal/shortcut/`, `build/darwin/` (keep and move `footprint-overlay.sh` and `footprint_test.go` to `build/`), `build/windows/`, `go.mod`, `go.sum`, `Makefile`, `lean_test.go`, `internal/cli/web_cli.go`.
- **Approach:** Delete the `!nogui` files and desktop-only packages, strip the `nogui` constraint from the surviving fallback files (`filedrag_other.go`, `fonts_other.go`), rewrite the CLI's `hasGUI`/`runWindow`/`runPanel` dispatch when `gui_off.go` goes, then remove the `nogui` tag so the Web UI and CLI always build (KTD1); keep `native/privacy-filter/`; keep the footprint overlay as a build input at `build/footprint-overlay.sh` and update the Makefile `OVERLAY` line to it; delete desktop commands from the CLI dispatch, remove `wails` and desktop-only dependencies from `go.mod`, and update Makefile targets and `lean_test.go` to the single build path. Keep `magpie web` and `magpie serve`.
- **Test scenarios:**
  - `go build ./...` succeeds with no `wails` module in `go.mod`.
  - `magpie web --no-open` starts and serves the Web UI page and JSON API.
  - `magpie` usage lists no app/tray/panel/autostart desktop commands.
  - `lean_test.go` builds the single path and still excludes gRPC tracing.
- **Verification:** `go vet ./...` and the CLI/web tests pass; `go list -deps .` contains no `wails` or GTK/WebKit packages.

### U5. Remove Library and Artifacts

- **Goal:** Delete Library, Artifacts, their markets, routers, and sharing helpers.
- **Requirements:** R2.
- **Dependencies:** U3, U4.
- **Files:** `internal/library/`, `internal/artifact/`, `internal/libshare/`, `internal/groupshare/`, `internal/skillscan/`, `internal/gui/library.go`, `library_share.go`, `artifacts.go`, `importlink.go`, `api.go`, `internal/cli/library*.go`, `artifacts_cli.go`, `internal/gateway/artifacts_*.go`, `internal/gateway/mcp.go` (Library-backed routers), `internal/mcpauth/`, `internal/memory/` references, `internal/gui/assets/` Library/Artifacts pages.
- **Approach:** Delete the packages and route registrations, remove Library and Artifacts pages from the Web UI, remove CLI commands, and remove gateway handlers for Artifacts and the Library-backed MCP/skill routers while keeping the gateway's own MCP endpoints (plugin tools, `web_search`, image tools). Keep `internal/gateway/own_mcp.go`'s `OwnMCPPath`/`OwnMCPTools` and the Web UI's gateway-key picker; delete only its `mcpauth`-backed `signedInMCP` helper. Keep Memory (R13); fast tools' removal from R2 completes in U9.
- **Test scenarios:**
  - Web UI routes for Library and Artifacts return not found and no nav entry renders.
  - CLI dispatch no longer recognizes `library`, `artifacts`, or `lib`.
  - Gateway still serves OpenAI/Anthropic/Gemini chat requests and plugin-tool MCP endpoints.
  - Memory tests pass after library imports are severed.
- **Verification:** `go test ./internal/gateway ./internal/gui ./internal/cli ./internal/memory` passes.

### U6. Remove sharing, sync, and Remote magpie

- **Goal:** Delete sync/backup, LAN sharing keys, and remote upstream features.
- **Requirements:** R4.
- **Dependencies:** U4, U5.
- **Files:** `internal/davsync/`, `internal/backup/`, `internal/gui/backup.go`, `remote.go`, `groups_share.go`, `api.go`, `archive.go`, `context_archive.go`, `internal/cli/backup_cmd.go`, `webdav_cli.go`, `main.go`, `internal/gateway` remote routes.
- **Approach:** Delete the sync/backup packages, Remote magpie routes, CLI commands, and Web UI entries; remove the LAN sharing UI while keeping gateway-key management as local authentication for the admin API, Docker/non-loopback binding, and the browser extension (R4); keep the local request archive (`RequestArchiveLocal`, `gateway.LocalArchive`) and the context card's archived-prompt readback by rewriting `archive.go` and `context_archive.go` to the local mode only (no sync-bucket branches). Keep `internal/upstream/` (vendor status pages on the Providers page).
- **Test scenarios:**
  - CLI no longer recognizes `backup`, `restore`, `webdav`, `s3`, `github`, or `azure`; `gateway-key` remains for local auth.
  - Web UI has no sync, backup, or remote-magpie routes; the local request archive and context card still work.
  - A non-loopback or admin-API request without a valid gateway key is refused; a local client reaches the gateway on its configured address.
- **Verification:** `go test ./internal/gui ./internal/cli ./internal/gateway` passes.

### U7. Remove TUI and TUI driving

- **Goal:** Delete the terminal UI and TUI-driving features.
- **Requirements:** R5.
- **Dependencies:** U4.
- **Files:** `internal/tui/`, `internal/tuihelper/`, `internal/tuidrive/`, `internal/cli/tui*`, `internal/cli/main.go`, `internal/gui` TUI-driving routes.
- **Approach:** Delete the TUI packages, CLI command, and driving routes; keep the plain CLI commands and Web UI.
- **Test scenarios:**
  - `magpie tui` is no longer a recognized command.
  - Web UI and CLI management commands still work.
- **Verification:** `go test ./internal/cli ./internal/gui` passes and TUI packages are absent.

### U8. Remove Sessions UI, subscription discovery, and Claude subscription bridge

- **Goal:** Remove agent-session UI/replay, agent sign-in discovery, and the Claude subscription bridge.
- **Requirements:** R7.
- **Dependencies:** U3, U5.
- **Files:** `internal/gui/sessions*.go`, `internal/gui/assets/` Sessions page, `internal/cli/sessions*.go`, `internal/gateway/claude_subscription.go`, `claude_runs.go`, `claude_warmup.go`, `claude_replay.go`, `claude_seal.go`, `internal/provider/` discovery paths, `internal/sessions/` page-facing code.
- **Approach:** Delete Sessions page routes, replay, and terminal-reopen surfaces; remove account discovery that reads agent sign-in files; delete the Claude subscription bridge handlers (`claude_subscription.go`, `claude_runs.go`, `claude_warmup.go`, `claude_replay.go`, `claude_seal.go`) while keeping the `internal/claudeseal` package for retained gateway/session callers. Keep the gateway's internal session aggregation needed by routing and usage (KTD5) and magpie's own subscription sign-in (KTD6).
- **Test scenarios:**
  - Sessions page and replay routes are absent; Usage page still reports tokens and cost.
  - No code reads agent sign-in files for account discovery.
  - Magpie's own sign-in flows still complete their tests.
  - Claude subscription bridge endpoints are absent while other providers still route.
- **Verification:** `go test ./internal/gateway ./internal/provider ./internal/usage ./internal/gui` passes.

### U9. Remove agent wiring and Profiles

- **Goal:** Remove all agent detection/config rewriting and its dependent features.
- **Requirements:** R2, R6, R15.
- **Dependencies:** U5, U6, U7, U8.
- **Files:** `internal/agent/`, `internal/agentplug/`, `internal/profile/`, `internal/fasttools/`, `internal/claudetui/`, `internal/uninstall/`, `internal/cli/uninstall_cli.go`, `internal/cli/` agent commands (`agent_config_cli.go`, `agent_uninstall_cli.go`, `profiles`, `claude_launch_cli.go`, `claude_desktop_launch_cli.go`, `wslrun`), `internal/gui/agent*.go`, `internal/gui/agents_off.go`, `internal/gui/api.go` agentplug reference, `internal/gui/assets/` Agents page, `internal/settingsmcp/`, `internal/browsermcp/`, `internal/imagemcp/` agent references.
- **Approach:** Delete agent wiring packages, agentplug (agent-config writers), Agents page, Profiles, agent version update, WSL wiring, fast tools (completing R2's fast-tools removal), skill router remnants, MCP router remnants, and Claude Desktop launcher; keep `internal/claudeseal/` for retained gateway callers. Strip `magpie uninstall` to removing magpie's own files (no agent restore, library, autostart, or shortcut steps). Keep gateway-served Memory, Web search, and image MCP endpoints (R15); remove only their agent-config-writing paths.
- **Test scenarios:**
  - No package imports `internal/agent`; `magpie ls` and `magpie <agent>` commands are gone.
  - Web UI has no Agents page or Profiles UI.
  - Gateway endpoints for Memory, `web_search`, and image tools still respond.
  - No code writes files under agent config directories.
- **Verification:** `go test ./internal/gui ./internal/cli ./internal/gateway ./internal/memory ./internal/imagemcp` passes.

### U10. Remove self-update, keep version helpers

- **Goal:** Remove magpie self-update while retaining version-comparison helpers used by kept code.
- **Requirements:** R8.
- **Dependencies:** U9.
- **Files:** `internal/update/`, `internal/cli/update_cli.go`, `serve_follow.go`, `serve_update.go`, `update_progress.go`, `internal/cli/main.go`, `data_cli.go`, `console_windows.go`, `internal/gui/update.go`, `whatsnew.go`, `stable_install.go`, `web.go`, `restart.go`, `datafolder.go`, `handover.go`, `api.go`, `internal/uninstall/uninstall.go`, `internal/provider/remote_update.go`, `internal/plugin/` callers, `Makefile`.
- **Approach:** Delete self-update, launcher, attestation, channels, notes, and GUI/CLI update surfaces; keep a small package exposing the API every retained importer calls — version helpers (`Newer`, `Released`, `Alive`), OS helpers (`ShellQuote`, `AsAdmin`, `ErrCanceled`, `Program`), and lifecycle helpers (`Executable`, `Reexec`, `Relaunch`, `GUI`, `AwaitPredecessor`, `Packaged`, `Writable`, `CanElevate`, `ComEnv`, `EnsureCompanion`, `ForgetInstallDir`) for retained `provider`, `plugin`, `gateway`, `cli`, `gui`, and `uninstall` (KTD3). Keep plugin npm updates.
- **Test scenarios:**
  - No update check, download, launcher, or self-replace path remains.
  - Plugin version comparison tests pass against the trimmed helpers.
  - `magpie update` is no longer a command and no GUI update route exists.
- **Verification:** `go test ./internal/plugin ./internal/provider ./internal/cli` passes; `grep` finds no self-update feed or `magpie-releases` reference in code.

### U11. Rewrite docs and write trim report

- **Goal:** Ship the slim docs and the trim report with before/after metrics.
- **Requirements:** R16, R18.
- **Dependencies:** U2-U10.
- **Files:** `README.md`, `README.zh-CN.md`, `docs/` (delete stale references, keep a slim reference and retained subsystem pages), `AGENTS.md`, `LESSONS.md`, `docs/trim-report.md`.
- **Approach:** Rewrite README for the gateway-only fork (setup, provider/plugin usage, agent base-URL wiring, Web UI/CLI), delete removed-module docs and sponsor content, trim `AGENTS.md` to retained subsystems, delete or slim `LESSONS.md`, then build `make cli` and measure after metrics using the U1 method and write the report with the removed-module list, before/after binary size, and before/after RSS (KTD7).
- **Test expectation:** none -- documentation and measurement; behavior is verified by U2-U10 tests.
- **Verification:** README and docs contain no sponsor, Library, Artifacts, desktop, sync, TUI, agent-wiring, or self-update instructions; `docs/trim-report.md` contains before/after binary size, RSS, package/LOC counts, and the removed-module list.

## Verification Contract

| Gate | Command | Applies to |
| --- | --- | --- |
| Vet | `go vet ./...` | Every unit after U4 |
| Unit tests | `go test ./...` | Every unit; targeted packages during the unit |
| Build | `make cli` | U1, U4, U11 |
| Web UI smoke | `magpie web --no-open` and fetch the page and `/api/providers` | U4, U5, U9 |
| Browser tests | `make test-ui` | U4, U5, U9 |
| Metrics | `make cli` binary size and RSS of a freshly started `magpie serve` | U1, U11 |
| Absence checks | `grep` for removed module names and external hosts in code and docs | U2-U11 |
| Cross-GOOS build | `GOOS=windows` and `GOOS=linux` `go build` checks for platform-tagged callers | U4, U10 |

### Requirement coverage

| Requirement | Owning unit(s) | Gate |
| --- | --- | --- |
| R1 | U3 | U3 provider/gui/plugin tests |
| R2 | U5, U9 | U5/U9 tests |
| R3, R9 | U4 | Web UI smoke, CLI usage check |
| R4 | U6 | U6 CLI/gateway tests |
| R5 | U7 | U7 CLI tests |
| R6 | U9 | U9 tests |
| R7 | U8 | U8 gateway/provider/usage tests |
| R8 | U10 | U10 plugin/provider tests |
| R10, R11, R13, R14 | retained; verified by the final gateway, plugin, usage, memory, and Web UI tests | `go test ./...`, Web UI smoke |
| R12 | U3 (partner seats removed, catalog kept) | plugin catalog test |
| R15 | U9 | gateway MCP endpoint test |
| R16 | U2, U11 | absence checks, docs check |
| R17 | all units | build and tests green after each unit |
| R18 | U1, U11 | `docs/trim-report.md` metrics |

## Definition of Done

- Every R1-R18 is satisfied and traced by the requirement coverage table above.
- Removed packages, routes, commands, pages, and tests are deleted, not disabled; no removed-feature flag or dead code remains.
- `go vet ./...` and `go test ./...` pass on the final tree; `make cli` builds.
- The gateway serves OpenAI Chat/Responses, Anthropic Messages, and Gemini endpoints; plugin Discover lists from the read-only catalog; Memory, `web_search`, and image MCP endpoints respond.
- No sponsor links, partner feed, click tracking, telemetry, or self-update feed remain.
- `docs/trim-report.md` holds the removed-module list and before/after binary size and RSS, with the measurement commands named.
- No abandoned-attempt code remains in the diff.
