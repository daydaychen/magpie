# magpie (gateway-only fork)

A slim fork of [magpie](https://github.com/yetone/magpie) that keeps only the local AI gateway: OpenAI Chat/Responses, Anthropic Messages and Gemini endpoints, provider plugins, accounts, routing groups, usage, privacy masking, Memory, web search, image/video tools, the browser Web UI and the CLI.

Agents connect by base URL only. This fork never reads or writes agent configuration files, does not self-update, and has no desktop app, TUI, Library, Artifacts, Sessions page, sync, or subscription account discovery.

## Build

Requires Go 1.26+.

```sh
make build      # native build (recommended on macOS: enables CoreML acceleration)
make cli        # CGO_ENABLED=0 binary at ./magpie (for size measurement / non-CGO builds)
```

## Run

```sh
./magpie serve                 # gateway on http://127.0.0.1:3425
./magpie web --no-open         # Web UI + gateway, link printed with a one-time key
```

- Gateway address: `http://127.0.0.1:3425` by default (`MAGPIE_ADDR` or Settings to change).
- Loopback requests need no key. Set a gateway key with `magpie gateway-key add <name>` for non-loopback binding (Docker, `MAGPIE_ADDR=0.0.0.0:3425`).
- `MAGPIE_WEB_KEY` keeps the Web UI key across restarts.

## Providers and routing

```sh
./magpie provider add deepseek sk-...     # preset provider
./magpie provider add custom k=v...       # custom provider
./magpie providers                        # list providers and models
./magpie models                           # every model as provider/model
./magpie groups                           # routing groups
./magpie usage                            # tokens and cost
./magpie gateway-key list                 # gateway keys
./magpie plugin add <package>             # install a provider plugin (npm/Bun)
```

Provider presets and plugins supply the provider coverage. Plugins Discover in the Web UI reads the read-only catalog on usemagpie.ai. Plugin updates stay enabled; magpie itself is updated by rebuilding from source.

## Connect agents

Point any agent at the gateway base URL:

- OpenAI Chat/Responses: `http://127.0.0.1:3425/v1`
- Anthropic Messages: `http://127.0.0.1:3425`
- Gemini: `http://127.0.0.1:3425/v1beta`

Use a model as `provider/model`, a routing group as `group/<id>`, or a bare model id.

## MCP tools

The gateway exposes Memory, web search (`web_fetch`) and image/video tools over MCP endpoints. Configure agents to call them at the gateway URL (see `magpie tools`). `magpie mcp image` also runs the image server over stdio.

## Retained extras

Privacy masking (Settings → Privacy), usage/cost/budgets/alerts, Omarchy theme, keep-awake, Docker and Termux builds, and the CLI (`magpie --help`).

## License

MIT
