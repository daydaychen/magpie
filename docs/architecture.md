# magpie 架构与数据流

> 本文按**当前运行实例**整理（2026-12-30，分支 `refactor/gateway-only-trim`，二进制 `v0.1.5880-34-gd099fe6a0-dirty`）。
> 记号约定：
> - **南北向（North-South）**：客户端/Agent → magpie 网关 → 上游模型与外部服务。
> - **东西向（East-West）**：magpie 进程与本机旁路进程、浏览器、MCP 客户端、本地文件/缓存之间的协作。

---

## 1. 当前部署形态

| 项 | 当前值 |
|---|---|
| 进程管理 | launchd `com.yetone.magpie.serve`（`KeepAlive`，异常退出自动拉起） |
| 启动命令 | `/Users/chentt/.local/bin/magpie serve --web=0.0.0.0:3430` |
| 网关监听 | `0.0.0.0:5678`（`MAGPIE_ADDR=0.0.0.0:5678`） |
| Web UI 监听 | `0.0.0.0:3430`，路径前缀 `/magpie/web`（`MAGPIE_WEB_BASE`） |
| 对外入口 | Tailscale Serve：`https://ct-mbp.tail89b997.ts.net/magpie` → `127.0.0.1:5678`；`/magpie/web` → `127.0.0.1:3430` |
| 鉴权 | 回环调用免网关 key；非回环调用使用网关 key；Web UI 使用 `MAGPIE_WEB_KEY` / 一次性链接 / Cookie |
| 子进程 | Bun plugin host（`~/.cache/magpie/bun/.../magpie-bun run --preload opens.js host.js`） |
| 静态资源 | Web UI 资源以 zip 形式内嵌在二进制（`packedassets`） |
| 日志 | `~/Library/Logs/magpie/serve.log` |

---

## 2. 总览架构图（南北向 + 东西向）

```mermaid
flowchart TB
  subgraph NS_IN["北向 · 客户端与入口"]
    Agents["Agents / API 客户端<br/>Claude Code · Codex · OpenCode ·<br/>其他 OpenAI / Anthropic / Gemini / Ollama 兼容客户端"]
    WebBrowser["浏览器<br/>Web UI"]
    MCPClients["MCP 客户端<br/>magpie mcp search / vision / memory"]
  end

  subgraph EDGE["边缘入口"]
    TS["Tailscale Serve<br/>ct-mbp.tail89b997.ts.net<br/>/magpie → 127.0.0.1:5678<br/>/magpie/web → 127.0.0.1:3430"]
  end

  subgraph MAGPIE["magpie 进程 · Go 单二进制 · launchd 托管"]
    GW["Gateway :5678<br/>OpenAI Chat / Responses · Anthropic Messages<br/>Gemini · Ollama · Images / Videos / Audio<br/>Embeddings / Rerank · Decisions · Realtime<br/>/v1/magpie/* · /mcp/magpie/*"]
    MW["中间件链<br/>鉴权 · CORS · 计数 · 限流 · 并发槽位 · 只读 key"]
    CORE["请求编排核心<br/>解析 → 模型解析/分组/回退 → 账号与 key 选择<br/>脱敏与还原 · 协议转换 · 流式代理"]
    REDACT["Masking / Redact<br/>规则 + 已知值 + AstrLink Guard 本地模型"]
    RT["路由与账号状态<br/>affinity · served · rests · sink · budgets"]
    USAGE["Usage / 账本<br/>usage.jsonl · usage-archive · kept-calls"]
    WEB["Web UI :3430<br/>/magpie/web + /api/*"]
    BUILTIN["内置插件 runtime<br/>plugins.yml · 当前 preset: all"]
    LOCALMCP["本地 MCP 服务<br/>web-search · vision · image · memory · tools"]
  end

  subgraph EW["东西向 · 本机旁路进程与资源"]
    BUN["Bun plugin host 子进程<br/>外部 npm 插件 · provider fetch<br/>stdio 帧协议 + 流式返回"]
    PF["pf-serve 辅助进程<br/>Privacy Filter 本地模型"]
    GUARD["AstrLink Guard<br/>进程内 ONNX 推理"]
    FILES["本地状态与缓存<br/>~/.config/magpie<br/>~/.cache/magpie"]
  end

  subgraph NS_OUT["南向 · 上游依赖"]
    VENDOR["LLM / 多模态上游<br/>Anthropic · OpenAI / ChatGPT 后端 · Gemini<br/>OpenRouter 及各类中转 · 插件 provider"]
    SEARCH["搜索 / 工具后端<br/>web search API · 图片 / 视频 / 音频服务"]
    HF["Hugging Face / npm registry<br/>模型与插件下载"]
    PROXY["本机代理 / egress<br/>netproxy · 每 provider 代理"]
  end

  Agents -->|"HTTP / SSE / WebSocket<br/>回环直连或经 Tailscale"| GW
  Agents --> TS
  WebBrowser --> TS
  TS -->|"/magpie"| GW
  TS -->|"/magpie/web"| WEB
  MCPClients -->|"Streamable HTTP / stdio"| GW

  GW --> MW --> CORE
  WEB <-->|"同进程 /api"| CORE
  CORE <--> REDACT
  REDACT <--> GUARD
  REDACT <-->|"管道协议"| PF
  CORE <--> RT
  CORE --> USAGE
  CORE --> BUILTIN
  CORE <-->|"Call / Fetch 流式"| BUN
  CORE --> LOCALMCP

  CORE -->|"直连或经代理"| PROXY --> VENDOR
  CORE -->|"订阅账号 / 部分原生路径"| VENDOR
  BUN -->|"插件 fetch"| VENDOR
  BUN -->|"插件 fetch"| SEARCH
  LOCALMCP --> SEARCH
  CORE --> FILES
  RT --> FILES
  USAGE --> FILES
  REDACT --> FILES
  HF -.->|"模型下载"| GUARD
  HF -.->|"插件下载"| BUN
```

---

## 3. 南北向：请求数据流

### 3.1 入口协议与路由

| 协议族 | 入口路径 | 说明 |
|---|---|---|
| OpenAI Chat | `POST /v1/chat/completions`、`/chat/completions` | 主入口之一，支持 SSE 流式 |
| OpenAI Responses | `POST /v1/responses`、`GET /v1/responses`（WebSocket） | 支持 Responses over WebSocket；`/v1/responses/compact` |
| Anthropic Messages | `POST /v1/messages`、`/v1/messages/count_tokens` | Claude Code 等客户端 |
| Gemini | `POST /v1beta/models/{model}:generateContent`、`/v1beta/interactions` | Gemini 原生形状 |
| Ollama 兼容 | `/api/chat`、`/api/generate`、`/api/tags`、`/api/show` | 给只认 Ollama 的客户端（如 Zed） |
| 多模态/工具 | `/v1/images/*`、`/v1/videos*`、`/v1/audio/*`、`/v1/embeddings`、`/v1/rerank`、`/v1/decisions`、`/v1/realtime` | 图像、视频、语音、向量、重排、分类、实时语音 |
| 原生透传 | `/v1/magpie/native/{provider}/{path...}` | 把 provider 自己的 API 原样转发 |
| Codex 后端 | `/backend-api/codex/*`、Codex catalog | Codex 订阅账号经 ChatGPT 后端 |
| 管理/观测 | `/v1/magpie/quotas`、`/quotas/history`、`/usage`、`/usage/requests`、`/route`、`/trace`、`/statusline`、`/concurrency`、`/limit`、`/admin/*` | Web UI、statusline、CLI、观测页 |
| 本地 MCP | `/mcp/magpie/web-search`、`/vision`、`/image`、`/memory`、`/tools` | Streamable HTTP；另有 `magpie mcp search / vision / memory` stdio 桥接（`magpie mcp image` 在 `internal/imagemcp`） |
| 信息/健康 | `GET /`、`/v1`、`/v1/models`、`/api/hello` | 网关发现、模型列表、健康检查（draining 时 503） |

### 3.2 请求处理流水线

```mermaid
flowchart LR
  A["客户端请求<br/>HTTP / SSE / WebSocket"] --> B["中间件链<br/>socketEntry · retryCapped · counted · headerLogged<br/>holdCatalog · corsGuard · callerGuard · routingUntold<br/>readOnlyGuard · keySurfaceGuard · keyLimited<br/>agentHeld · keySessions · keySlots"]
  B --> C["请求体读取与限额<br/>body cap · 协议解析"]
  C --> D["客户端识别与规范化<br/>agent / clone / session / tier / model alias"]
  D --> E["模型解析<br/>provider.Resolve · routing group · fallback"]
  E --> F["候选与账号选择<br/>candidates · affinity · rests · sink<br/>权重/顺序/轮询/最少使用 · 并发/RPM/预算"]
  F --> G{"是否需要脱敏"}
  G -->|"是"| H["Masking / Redact<br/>规则 + 已知值 + 本地模型<br/>fail-closed"]
  G -->|"否 / 该路由豁免"| I["上游适配"]
  H --> I
  I --> J{"上游类型"}
  J -->|"内置 provider"| K["HTTP 客户端<br/>协议转换或原生 relay<br/>直连 / provider 代理 / egress"]
  J -->|"插件 provider / 插件账号"| L["Bun plugin host<br/>Fetch 流式帧"]
  J -->|"Codex 订阅"| M["ChatGPT 后端"]
  K --> N["上游 LLM / 多模态服务"]
  L --> N
  M --> N
  N --> O["响应流式返回<br/>SSE / WebSocket / 二进制"]
  O --> P["还原占位符<br/>unmask · 缓存/用量修正"]
  P --> Q["返回客户端"]
  O --> R["记账与状态更新<br/>usage.Append · route trace<br/>affinity/served 合并写 · 失败/限流 rest"]
  R --> S["本地存储<br/>~/.config/magpie · ~/.cache/magpie"]
```

### 3.3 一次南北向请求的时序

```mermaid
sequenceDiagram
  autonumber
  participant C as 客户端 / Agent
  participant G as Gateway 中间件
  participant R as 路由 / 账号选择
  participant M as Masking / Redact
  participant P as Provider 适配 / 插件
  participant U as 上游服务
  participant S as 本地状态 / 账本

  C->>G: HTTP/SSE 请求 + 网关 key（非回环时）
  G->>G: 鉴权、CORS、并发/限流、请求体限额
  G->>R: 解析模型 / 分组 / 回退
  R->>R: 候选排序、affinity、rests、预算检查
  R-->>G: 选定 provider + 账号/key
  G->>M: 请求体脱敏（规则 + 已知值 + 本地模型）
  M-->>G: 脱敏后请求体 + 占位符表
  G->>P: 适配目标协议 / 原生 relay / 插件 Fetch
  P->>U: 转发请求（可经代理）
  U-->>P: 流式响应
  P-->>G: 响应流 / 帧
  G->>M: 响应流中还原占位符
  G-->>C: SSE / WebSocket / 完整响应
  G->>S: usage.Append、route trace、affinity/served 延迟合并写
```

---

## 4. 东西向：本机协作与旁路

| 对端 | 通道/协议 | 方向与用途 | 进程/位置 |
|---|---|---|---|
| Bun plugin host | 子进程 stdin/stdout 帧协议（带长度/背压），流式 `Fetch` | 外部 npm 插件：provider 登录/刷新、模型列表、请求 fetch、搜索/工具、checkin 等 | `~/.cache/magpie/bun/.../magpie-bun`，脚本在 `~/.cache/magpie/plugin-host/` |
| AstrLink Guard | 进程内调用（ONNX / CoreML / CPU） | 脱敏本地模型，识别中英文敏感信息 | 模型文件 `~/.cache/magpie/astrlink-guard/` |
| Privacy Filter | 辅助进程 `pf-serve` 管道 | 可选本地 PII 模型，按需启动、空闲退出 | 模型文件 `~/.cache/magpie/`（pii Root） |
| MCP 客户端 | Streamable HTTP `/mcp/magpie/*`；或 `magpie mcp search / vision / memory` / `magpie mcp image` 的 stdio 桥 | agent 调用 web search、vision、image、memory、tools | 客户端进程 |
| Web UI | 同进程 HTTP：`/magpie/web` 静态页 + `/api/*` JSON API | 浏览器管理设置、providers、用量、路由、插件等 | 端口 `:3430` |
| 本地状态文件 | 文件系统 + `filelock` / 锁文件 | 配置、历史、缓存、账本、脱敏快照等 | `~/.config/magpie`、`~/.cache/magpie` |
| 本机代理 | `netproxy` / provider 级代理 / egress | 上游请求出网、插件 host 的代理注入 | 本机代理或系统网络 |
| 模型/插件下载 | HTTPS | 下载 AstrLink Guard 权重、Bun、npm 插件、Discover 目录 | Hugging Face / npm registry / GitHub |
| 插件 ↔ 网关 | 插件通过 `MAGPIE_ADDR` 回调网关 | 插件自身需要访问网关 API 或代理请求 | 回环 HTTP |

### 内置插件（Go，进程内）

- 插件清单：`plugins/` 下 `budget`、`gateway`、`groups`、`middleware`、`redact`、`rotation`、`routing`、`search`、`tools`、`usage`、`warmups`、`all`。
- 由 `internal/pluginrt` 按 `Requires/Provides` 顺序装配，配置在 `~/.config/magpie/plugins.yml`（当前 `preset: all`，全部内置插件开启）。
- 与外部 npm 插件（Bun host）区分：内置插件是 Go 包，直接注册到网关/设置/窗口服务，不经过子进程。

---

## 5. 存储介质与持久化策略

### 5.1 目录分层

```mermaid
flowchart TB
  subgraph CFG["~/.config/magpie · 配置与运行状态"]
    DUR["持久配置<br/>settings.json · providers.json · logins.json<br/>plugins.json · caller-keys.json · redact.key<br/>写入：writeFileAtomic（临时文件 + fsync + rename）"]
    HOT["热路径提示状态<br/>affinity.json · served.json<br/>quota-history.json + .journal · balance-history.json<br/>credits-daily.json · quotas.json · key-rates.json<br/>account-seats.json · claude-said-out.json<br/>写入：writeFileEphemeral（rename，无 fsync）或合并窗口"]
    LOG["追加日志<br/>usage.jsonl + usage-archive/YYYY-MM.jsonl.gz<br/>masking/YYYY-MM-DD.jsonl<br/>redact-sent.journal · routing/YYYY-MM-DD.jsonl.zst + .idx<br/>写入：追加/压缩块，无 fsync"]
    SNAP["脱敏快照<br/>redact-sent<br/>首次或 journal >= 4MB 时压缩重写"]
    DATA["较大数据目录<br/>kept-calls/ · routing/ · plugins/ · icons/<br/>masking/ · agnes-browser/ · inkstone-browser/"]
    BAK["恢复与锁<br/>*.bak · auto-backups/ · *.lock"]
    MEM["Memory（启用时）<br/>memory/*.md · meta.json · index.json · journal.json"]
  end

  subgraph CACHE["~/.cache/magpie · 可重建缓存"]
    C1["bun/ · plugin-host/"]
    C2["astrlink-guard/ · models/"]
    C3["sessions.json · requests-v1.bin · calls-v15/<br/>page-v1.json · v2.json · catalog 缓存"]
  end

  subgraph OTHER["其他介质"]
    L["~/Library/Logs/magpie/serve.log"]
    UP["上游服务端（不落本机）"]
  end

  DUR --> BAK
  HOT --> BAK
  LOG --> SNAP
  DUR -.->|"缓存可重建"| C1
  DUR -.->|"日志输出"| L
```

### 5.2 当前目录体量（2026-12-30）

| 路径 | 体量 | 性质 |
|---|---:|---|
| `~/.config/magpie/agnes-browser/` | 129 MB | 插件/登录用浏览器配置目录（非 Magpie Browser 扩展） |
| `~/.config/magpie/inkstone-browser/` | 63 MB | 同上 |
| `~/.config/magpie/icons/` | 20 MB | 图标缓存 |
| `~/.config/magpie/plugins/` | 11 MB | 外部插件安装目录（`node_modules` / `dist`） |
| `~/.config/magpie/kept-calls/` | 10 MB | 保留的请求样本 |
| `~/.config/magpie/masking/` | 3 MB | 脱敏命中记录（按日 jsonl + checked 索引） |
| `~/.config/magpie/routing/` | 2.7 MB | 路由轨迹（新格式按日 `.jsonl.zst` 块压缩 + `.idx` 索引；旧 `.jsonl`/`.jsonl.gz` 仍可读） |
| `~/.config/magpie/usage.jsonl` | 2 MB | 调用账本热区（每请求追加一行；7 天前记录轮转到 `usage-archive/`） |
| `~/.config/magpie/usage-archive/` | 按需 | 调用账本月度 gzip 归档（`YYYY-MM.jsonl.gz`） |
| `~/.config/magpie/redact-sent` | 804 KB | 脱敏已发送文本快照 |
| `~/.config/magpie/redact-sent.journal` | 48 KB | 增量追加日志（达到 4 MB 压缩进快照） |
| `~/.config/magpie/affinity.json` | 29 KB | 会话→应答账号亲和提示，60s 合并写 |
| `~/.config/magpie/quota-history.json` | 36 KB | 配额历史曲线，无 fsync |
| `~/.cache/magpie/claude-code/` | 393 MB | 工具/运行时缓存 |
| `~/.cache/magpie/bun/` | 107 MB | Bun 运行时与插件 host |
| `~/.cache/magpie/astrlink-guard/` | 99 MB | 本地脱敏模型权重 |
| `~/.cache/magpie/requests-v1.bin` | 13 MB | 请求索引缓存 |
| `~/.cache/magpie/sessions.json` | 8 MB | 会话聚合缓存 |
| `~/.cache/magpie/models.json` | 7.2 MB | 模型目录缓存 |

### 5.3 写入策略

| 类别 | 代表文件 | 写入方式 | fsync | 崩溃影响 |
|---|---|---|---|---|
| 持久配置 | `settings.json`、`providers.json`、`logins.json`、`plugins.json`、`caller-keys.json` | `writeFileAtomic`：临时文件 + fsync + rename，保留 `.bak` | 是 | 不丢已确认配置 |
| 提示/缓存状态 | `served.json`（30s 合并）、`affinity.json`（60s 合并）、`quota-history.json`（快照 + `.journal` 追加，4MB 压缩）、`balance-history.json`、`credits-daily.json`、`wallet-spend.json`、`balance-probes.json`、`quota-last.json`、`key-rates.json`、`account-seats.json`、`claude-said-out.json` | `writeFileEphemeral`：临时文件 + rename，不 fsync；部分带时间合并；quota-history 只追加 journal | 否 | 最多丢最后一次读数/提示，仅影响一次查找或路由 |
| 账本追加 | `usage.jsonl`（近 7 天）、`usage-archive/YYYY-MM.jsonl.gz`（更早按月 gzip 归档）、`masking/*.jsonl`、`routing/*.jsonl.zst` + `.idx` | 追加写；`usage.jsonl` 保持文件句柄常开；routing 按 64 条一块 zstd 压缩并写索引（2s 合并）；usage 轮转归档 | 否 | 可能丢最后一行/最后 2s 路由，读取方按行解析容错 |
| 脱敏增量 | `redact-sent.journal` | 追加带长度前缀 block，5s flush 新增条目 | 否 | 尾部半截在读取时丢弃并截断 |
| 脱敏快照 | `redact-sent` | journal ≥ 4 MB 或首次时全量重写 | 是 | 只在压缩时发生 |
| 恢复与锁 | `*.bak`、`auto-backups/`、`*.lock` | `lastgood` 自动备份；运行期锁 | — | 用于配置损坏恢复与多进程互斥 |
| 缓存 | `~/.cache/magpie/*` | 可重建，按需写入 | 否 | 删除后自动重建 |

---

## 6. 关键约束

1. **单一网关实例**：通过 `gateway.serving.lock` 等锁文件保证同一端口只有一个 magpie 服务；Web 进程在网关被占时只展示状态。
2. **脱敏 fail-closed**：强制脱敏的 key 若拿不到可读上下文的 masker，直接拒绝请求，不会明文外发。
3. **内置插件默认全开**：`plugins.yml` 的 `preset: all`；被用户实际使用的插件即使标为 off 也会保持启用。
4. **精简 fork 边界**：不包含桌面端/TUI/Library/Artifacts/Sessions 页面/同步分享/自更新/agent 配置改写；保留网关、provider、插件、路由、用量、预算、脱敏、Memory、搜索、图片视频、CLI 与 Web UI。
5. **用量只统计经过网关的调用**：Usage 只读取 `usage.jsonl` 及其归档；不再扫描 agent 本地会话文件、不做会话与网关调用的配对去重、不做 session 归因（会话账号/日志供应商标识/官方登录）；已移除应用上报调用（reported）、多机同步用量（usage-others）与请求变更流 feed；Usage 页仅保留「概览」「请求」两个标签。
5. **订阅账号限制**：Claude 订阅账号（`Account.Agent == "claude"`）在本 fork 中不提供转发，需使用 API key provider；Codex 订阅账号走 ChatGPT 后端路径。
6. **已移除 Magpie Browser 扩展链路**：`/mcp/magpie/browser`、`/v1/magpie/browser`、`/v1/magpie/browser/extension` 已删除（返回 404）；`Key.Browser` / `ScopeBrowser` / `internal/browserext` / `internal/browsermcp` 已移除；`magpie mcp search / vision / memory` 由 `internal/mcprelay` 提供。
