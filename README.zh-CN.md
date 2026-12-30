# magpie（仅网关精简分支）

这是 [magpie](https://github.com/yetone/magpie) 的精简分支，只保留本地 AI 网关：OpenAI Chat/Responses、Anthropic Messages、Gemini 端点，供应商插件、账号、路由组、用量与成本、隐私脱敏、Memory、Web 搜索、图像/视频工具、浏览器 Web UI 与 CLI。

Agent 仅通过 base URL 手动接入。本分支不读写任何 agent 配置文件，不含桌面端、TUI、Library、Artifacts、Sessions 页面、同步/共享、订阅账号发现和自更新。

## 构建

需要 Go 1.26+。

```sh
make build      # 本机构建（macOS 推荐，启用 CoreML 硬件加速）
make cli        # CGO_ENABLED=0，产物 ./magpie（仅用于体积测量或无 CGO 构建）
```

## 运行

```sh
./magpie serve                 # 网关，默认 http://127.0.0.1:3425
./magpie web --no-open         # Web UI + 网关，打印一次性登录链接
```

- 默认监听 `http://127.0.0.1:3425`（可用 `MAGPIE_ADDR` 或设置修改）。
- 回环请求免 key；非回环监听（Docker、`MAGPIE_ADDR=0.0.0.0:3425`）需用 `magpie gateway-key add <name>` 创建网关 key。
- `MAGPIE_WEB_KEY` 可在重启间保留 Web UI key。

## 供应商与路由

```sh
./magpie provider add deepseek sk-...     # 预设供应商
./magpie provider add custom k=v...       # 自定义供应商
./magpie providers                        # 查看供应商
./magpie models                           # 查看全部模型
./magpie groups                           # 路由组
./magpie usage                            # 用量与成本
./magpie gateway-key list                 # 网关 key
./magpie plugin add <package>             # 安装供应商插件（npm/Bun）
```

供应商覆盖由预设与插件提供；Web UI 的 Plugins Discover 只读 usemagpie.ai 插件目录。插件 npm 更新保留，magpie 自身通过重新构建更新。

## 接入 Agent

将 agent 指向网关地址：

- OpenAI Chat/Responses：`http://127.0.0.1:3425/v1`
- Anthropic Messages：`http://127.0.0.1:3425`
- Gemini：`http://127.0.0.1:3425/v1beta`

模型写 `provider/model`、路由组写 `group/<id>` 或直接写模型 id。

## MCP 工具

网关提供 Memory、Web 搜索（`web_fetch`）、图像/视频工具的 MCP 端点，可在 agent 中配置网关地址（`magpie tools` 查看）。`magpie mcp image` 提供 stdio 版图像服务。

## 保留的附加功能

隐私脱敏（设置 → 隐私）、用量/成本/预算/提醒、Omarchy 主题、保持唤醒、Docker 与 Termux 构建，以及 CLI（`magpie --help`）。

## 许可

MIT
