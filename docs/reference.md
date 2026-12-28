# magpie gateway-only reference

## Entry points

- `magpie serve` — gateway only, default `http://127.0.0.1:3425`.
- `magpie web [--addr host:port] [--no-open]` — browser Web UI and gateway.
- `magpie <command> --help` — command usage.

## Gateway endpoints

- OpenAI: `/v1/chat/completions`, `/v1/responses`, `/v1/models`, `/v1/embeddings`, `/v1/rerank`
- Anthropic Messages: `/v1/messages`
- Gemini: `/v1beta/models/{model}:generateContent`
- Images/video/audio: `/v1/images/generations`, `/v1/images/edits`, `/v1/videos`, `/v1/audio/*`
- MCP: `/mcp/magpie/...` (Memory, web search `web_fetch`, images)
- Admin/management: `/v1/magpie/*` (quotas, usage, route, keys, admin), plus the Web UI JSON API under `/api/`

## Configuration

- Config/cache: `$XDG_CONFIG_HOME/magpie`, `$XDG_CACHE_HOME/magpie` (or `~/.config/magpie`, `~/.cache/magpie`).
- Gateway address: `MAGPIE_ADDR` or Settings.
- Gateway keys: `magpie gateway-key list|add|rotate|remove|limit|models|accounts|...` (loopback needs no key; non-loopback and the browser extension use keys).
- Web UI key: `MAGPIE_WEB_KEY` or the one-time link printed by `magpie web`.

## Retained surfaces

- Providers/accounts (API keys and magpie's own subscription sign-in), plugin runtime (npm/Bun) and read-only Discover catalog, routing/fallback/routing groups.
- Usage and cost, budgets, OTLP export, alerts; privacy masking; Memory; web search; image/video tools; browser extension.
- CLI and browser Web UI, Omarchy theme, keep-awake, Docker/Termux builds.

## Not in this fork

Agent wiring/config editing, desktop app, TUI, Library, Artifacts, Sessions page/replay, sync/sharing, subscription account discovery, Claude subscription bridge, self-update, Profiles, fast tools, skill/MCP routers, `site/`, release pipelines.
