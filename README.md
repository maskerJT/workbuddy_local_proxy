# WorkBuddy Local Proxy

[![CI](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-informational)](LICENSE)

**在 Windows 上用自己的 OpenAI API 接入 WorkBuddy。** 可以单独启用生图工具、聊天兼容代理，或一起使用。已用 TUN 跑通聊天的用户只需添加生图连接器。

[**下载 Windows x64 版（大多数 Intel / AMD 电脑）**](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-amd64.zip) · [Windows ARM64 版（骁龙等 ARM 电脑）](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-arm64.zip) · [版本说明和校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)

可以用命令行安装，或手动解压 ZIP。无需管理员权限、Python 或 Node.js。独立社区项目，采用 MIT 许可，与腾讯和 OpenAI 无隶属关系。

## 命令行安装（推荐）

在 **Windows PowerShell 5.1 或 PowerShell 7** 中粘贴下方整行。它会从本项目下载并运行[安装脚本](install.ps1)，请先确认信任此仓库。需要手动检查文件的用户可以直接用上方 ZIP。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1)))
```

安装器自动识别 Windows x64 / ARM64，下载固定版本的 GitHub 发布包，先核对脚本中固定的 SHA-256，再执行离线自检。安装位置为 `%LOCALAPPDATA%\Programs\WorkBuddyLocalProxy\bin`，会添加到当前用户的 PATH。它不会启动服务、配置自启、读取密钥或修改 WorkBuddy。安装后可在同一窗口检查版本并运行自检。

```powershell
wbproxy version
wbproxy check
```

**只想增加生图功能？** 保持原来的聊天代理和 TUN，在同一窗口执行 `wbproxy images`。按向导提示输入 API Key，接着按下文的[生图步骤](#用自己的-openai-api-生图)添加连接器。不要把密钥写在命令行参数里。

| 命令 | 用途 |
| --- | --- |
| `wbproxy images` | 设置生图凭据并复制 MCP 配置 |
| `wbproxy image-config` | 重新显示不含密钥的 JSON |
| `wbproxy start` | 启动聊天代理，保留这个终端窗口。已有同端口服务时无需启动第二次 |
| `wbproxy proxy` | 通过本机 HTTP 代理启动聊天兼容服务 |
| `wbproxy status` | 打开默认 8765 端口状态页 |
| `wbproxy remove-key` | 确认后移除当前用户的本地生图凭据 |
| `wbproxy help` | 查看可用命令 |

**更新**时重新运行安装命令即可。若提示程序在用，请先关闭命令行安装的代理并断开对应的生图连接器。重复安装不会重复写入 PATH。切换到 CLI 后，原手动解压目录不会被接管。若之前手动导入过生图配置，请用 `wbproxy image-config` 更新连接器中的路径。

**卸载**前先停止 CLI 启动的服务并在 WorkBuddy 里移除对应连接器。如果还要移除保存的生图凭据，请先运行 `wbproxy remove-key`。以下命令保留图片和凭据，只删除本安装器管理的程序及其添加的用户 PATH 项。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1))) -Uninstall
```

## 手动解压

| 我想做什么 | 解压后从这里开始 |
| --- | --- |
| 用自己的 OpenAI API 生图 | 双击 **`Setup-Images.cmd`**，无需启动或替换聊天代理 |
| 解决聊天已答完又报错 10000 | 双击 **`workbuddy-local-proxy.exe`**，见[聊天代理](#聊天代理) |
| 聊天代理直连失败，有可信的本机 HTTP 代理 | 双击 **`Start-with-proxy.cmd`** |
| 移除生图凭据 | 双击 **`Remove-Images-Key.cmd`**，输入 Y 确认 |

## 用自己的 OpenAI API 生图

**Windows 桌面版可选功能，从 v0.2.0 开始提供。** 通过本地 MCP 连接器 `openai-images` 提供 `openai_generate_image`。每次生成一张 PNG，使用你的 OpenAI API 额度。需要能访问图像模型的 OpenAI API Key 和支持本地 stdio 连接器的 WorkBuddy 版本。

1. **解压到固定目录**。双击 `Setup-Images.cmd`，仅在向导黑色窗口中粘贴自己的 OpenAI API Key，按回车。输入不会显示。向导将凭据保存在当前用户的 Windows 凭据管理器中，并把**不含密钥**的 MCP 配置复制到剪贴板。请确认看到“已复制”，或手动复制向导显示的整段 JSON。不要把密钥粘贴到聊天、连接器或网页中。
2. **添加连接器**。打开 WorkBuddy → 连接器 → [自定义连接器](https://www.workbuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/Connector)，选择本地 MCP / stdio，粘贴 JSON 并保存、启用。如果界面分栏填写，名称为 `openai-images`，命令为向导显示的 EXE 完整路径，参数为 `-image-mcp`，不填环境变量。工具列表出现 `openai_generate_image` 即表示连接成功。安装和列出工具不调用生图接口。
3. **新建本地对话**。选一个支持工具调用的模型，启用这个连接器。发送下面这句话。检查工具名称，只在本机「WorkBuddy Local Proxy · 确认 OpenAI 生图」弹窗中核对提示词、模型和画幅后决定是否生成。若 WorkBuddy 另弹内置 ImageGen 的扣积分提示，请拒绝。

> 只调用一次 openai_generate_image，生成一张横版水彩雪山日出图，返回文件路径。如果工具不可用或失败，请停止，不要自动重试或使用内置 ImageGen。

**取图**　在文件资源管理器的地址栏粘贴 `%USERPROFILE%\WorkBuddy Images`。工具返回新文件的绝对路径，不把图片字节回传给聊天模型。首次使用可在本机确认框选“否”验证流程，此时不会提交生图请求。

### 生图的计费和权限

- 本工具调用 [OpenAI Images API](https://developers.openai.com/api/docs/guides/image-generation) 的 `POST /v1/images/generations`，默认模型 `gpt-image-2.5-flare`，质量 `medium`。提示词最长 4000 字符。画幅 `shape` 可以是方形 `square`（默认 1024×1024）、横版 `landscape`（1536×1024）或竖版 `portrait`（1024×1536）。仅支持文生图。
- 每次点击“是”才向 OpenAI 提交一次生图请求。工具不调用 WorkBuddy 内置 ImageGen，不更改 WorkBuddy 选工具或计费的逻辑。其他模型和工具仍可能单独计费。请核对 [OpenAI API 用量](https://platform.openai.com/usage) 和 [WorkBuddy 积分明细](https://www.workbuddy.cn/docs/workbuddy/Usage)。超时、取消已提交的请求或保存失败时，仍有产生费用的可能。
- 工具只接受提示词和画幅。程序会将完整的生图提示词发送给 OpenAI。确认弹窗最多预览 220 个字符，避免在描述中包含敏感信息。程序不记录提示词和密钥日志。WorkBuddy 会收到本机路径，可能含 Windows 用户名。
- 生图进程独立使用 Windows 凭据 `WorkBuddyLocalProxy/OpenAIImages`，不会读取聊天模型配置，不新增 HTTP 监听端口，也不计入聊天代理状态页。请仅在可信的 Windows 账户下使用。向导更新剪贴板时不会清除已有剪贴板历史。
- 手动更换密钥时重新运行向导。移动目录后重新运行向导，按回车复用现有凭据，再更新连接器的路径。停用时先删除 WorkBuddy 中的连接器，双击 `Remove-Images-Key.cmd` 移除凭据。此操作保留图片和聊天配置，OpenAI 端的 Key 仍然有效。

### 生图故障排查

| 现象 | 处理方法 |
| --- | --- |
| 没有发现工具 | 确认完整解压、EXE 路径有效、连接器已启用。新建本地对话，检查模型开启了工具调用 |
| 弹出 WorkBuddy 积分提示 | 拒绝内置 ImageGen，明确指定 `openai_generate_image`。本工具无法替换内置工具 |
| 401 / 403 / 429 | 分别核对生图密钥、项目权限与组织验证、API 额度与速率限制 |
| 网络连接失败 | 使用已生效的系统路由或 TUN。若需要本机 HTTP 代理，运行下方的带端口向导并重新导入配置 |
| 等待超时 | 查看图片目录与 API 用量后再决定是否重试。HTTP 请求最长等待 4 分钟，客户端可能提前超时 |

高级用户可在解压目录中运行以下 PowerShell 命令。第一条仅显示无密钥的配置。第二条中的 7890 是示例，请改为你信任的本机 HTTP 代理实际端口。已使用 TUN 的用户无需指定端口。

```powershell
.\workbuddy-local-proxy.exe -image-config
.\workbuddy-local-proxy.exe -setup-images -proxy-port 7890
```

## 聊天代理

**WorkBuddy 已经答完，却又弹出 `Custom model error · 10000`？** 如果日志同时出现 `inputTokensDetails`、`cache_write_tokens_details` 和 `expected number, received object`，这个小工具可以帮你处理不兼容的用量字段。其他原因也可能触发 10000，请先核对症状。

1. **在运行 WorkBuddy 的同一台电脑上**解压 ZIP，双击 `workbuddy-local-proxy.exe`。程序先离线自检，再打开[本机状态页](http://127.0.0.1:8765/)。最小化控制台窗口即可，网页可以关闭。首次使用可点 **检测网络（无需密钥）**。显示无法连接或 502 时，请看下方网络排查。
2. **复制地址**。进入 WorkBuddy → 设置 → 模型。如果已经在使用 OpenAI Responses API 且关闭了自定义协议，只需把原来的 `https://api.openai.com/v1` 改为 `http://127.0.0.1:8765/v1`。首次添加见下表。
3. **验证完整对话**。保存后新建任务，手动选中自定义模型，发送“只回复 23 加 19 的结果，不用工具”。确认状态页转发次数增加、得到 42，且任务结束时没有再弹 10000。真实调用会使用 OpenAI API 额度。

| WorkBuddy 中的选项 | 建议值 |
| --- | --- |
| 提供商 Provider | 自定义 Custom |
| 地址 Endpoint | `http://127.0.0.1:8765/v1` |
| 模型名 Model Name | `gpt-6.2-sol` |
| API Key | 只在 WorkBuddy 中填写自己的 OpenAI API Key |
| OpenAI Responses API | **开启** |
| 自定义协议 Custom Protocol | **关闭**，由客户端追加路径 |
| 工具调用、图片输入、推理 | 按需开启。Sol 建议推理强度 Medium，勿选 none |
| 输入和输出上限 | 保持默认 |

### 操作提示

- 如果客户端要求完整路径，可**保留 OpenAI Responses API 开启**，开启自定义协议并改填 `http://127.0.0.1:8765/v1/responses`。两种设置最终都应发出 `POST /v1/responses`。
- 不同版本的选项可能不同。[WorkBuddy 官方说明](https://www.workbuddy.ai/docs/zh/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/Model-Configuration) 主要介绍 Chat Completions。若找不到 **OpenAI Responses API** 开关，先检查更新。仅切换“自定义协议”无法把 Chat Completions 转为 Responses。
- **停止聊天代理**时，先将 WorkBuddy 地址改回原值，再按 Ctrl+C 或关闭代理窗口，若生图连接器仍在使用该目录，请保留其中的程序。下次使用本地地址前先启动代理。
- 如果 Windows 提示发布者未知，发行包未做代码签名。可以先核对 SHA-256 或从源码构建。请保留系统安全防护。

## 遇到 502 或「无法连接 OpenAI」

转发次数增加表示 WorkBuddy 已经连到本程序。状态页的 **检测网络（无需密钥）** 只向 `https://api.openai.com/v1/models` 发送一次不带密钥、对话和账号信息的 GET 请求，不调用模型，不改变转发统计。显示「已到达 OpenAI 认证入口」说明本次网络检测通过。无密钥检测出现 401 属正常情况，正式对话的 401 仍要排查密钥。

1. 先开启平时使用的网络软件。双击 `workbuddy-local-proxy.exe` 默认直连，遵循系统路由。如果 VPN 覆盖此程序，直接检测即可。
2. **直连失败，且网络软件提供本机 HTTP 或混合端口** 时，关闭旧的黑色窗口，双击同目录的 **`Start-with-proxy.cmd`**。如果检测到 Windows 设置中的本机代理，核对端口后按回车。否则查看你信任的软件中 HTTP 或 Mixed 端口，输入数字后按回车。这里不要填 API Key 或 WorkBuddy 使用的 8765。
3. 刷新页面，确认「当前线路」显示正确的本机代理端口，再点 **检测网络**。通过后保持窗口运行，WorkBuddy 里的地址、密钥不变，新建任务测试。以后走此线路时仍使用该脚本启动。
4. 如果只有全局 VPN、没有本机 HTTP 端口，请继续用 EXE，查看 VPN 是否允许该程序访问 `api.openai.com`。如遇证书错误，请核对系统时间和网络，不要关闭证书验证。

只有主动使用代理启动方式时才会读取当前用户的 Windows 手动代理设置，程序不修改系统设置。仅支持 `127.0.0.1` 上无需额外认证的 HTTP 代理（支持 HTTPS CONNECT），不扫描端口、不读取环境代理、不支持纯 SOCKS、远程代理或 PAC 脚本。目标始终是 OpenAI 官方 HTTPS 接口。代理连接失败不会自动回退直连。请仅使用可信的网络软件。

## 看懂状态页

状态页每 3 秒更新。转发次数含尝试转发的连接测试，修正次数按被改写的正式响应或流式事件累计，重启清零。启动自检不访问网络，不验证密钥或账户权限。

### 遇到「模型服务拒绝了测试请求」

**老版本显示请求 0、修正 0、HTTP 400** 时，连接测试被代理本地拦截。请先退出旧窗口，再解压并运行 **v0.1.1 或更高版本**，刷新状态页核对版本号。地址和密钥不用更换。也可直接保存配置，用新对话测试。

部分 WorkBuddy 版本会用 Chat Completions 格式测试连接，即使实际任务已选 Responses API。自 v0.1.1 起，代理对固定的单条 `Reply with OK.`、上限 1 token 的测试请求做专门转换。每点击一次会向所选模型发起一次真实的 Responses 请求，设置 `store: false`，最多 128 个输出 token（包含推理），会消耗 API 额度。只在收到已完成且有文本的真实响应时返回成功，并保留上游 HTTP 错误。该测试不会触发缓存明细修正计数。正式对话仍须开启 Responses API。

| 现象 | 先做什么 |
| --- | --- |
| 没弹出浏览器 | 检查控制台显示启动成功，再打开 http://127.0.0.1:8765/ |
| 端口已被使用 | 先确认原控制台是否仍在运行。无法确认时勿发送密钥，改用下文的其他端口 |
| 转发为 0 | 选择自定义模型并新建对话。地址用字面量 `127.0.0.1`，不要换成局域网 IP。路径被拒绝的请求不计数 |
| 连接测试报错 | 连接测试和正式请求可能不同。用新任务核验，并查看状态页提示。程序不会伪造成功响应 |
| 路径错误或提示 Chat Completions | 检查 Responses 开关及自动补全，确保路径以单个 `/v1/responses` 结束 |
| 401 / 403 | 核对密钥、项目及模型权限。本工具也会拒绝来自浏览器网页的 API 调用及 Host 不匹配的请求 |
| 429 | 请检查额度或速率限制 |
| 502 | 先看数字下方的提示，再点「检测网络」。若为上游返回 502，检查服务状态。若为网络连接失败，按上方 502 指引排查 |
| 200 但修正为 0 | 这次可能没有嵌套字段。若任务已完成，无需额外处理。HTTP 200 不能保证所有流式事件均成功 |
| 仍有 10000 | 检查是否选对模型，查看 WorkBuddy 的具体错误路径。请勿公开完整日志、请求体、账户资料或密钥 |

## 聊天代理的原理和边界

```text
WorkBuddy → 127.0.0.1:8765 → https://api.openai.com
          ← 修正用量明细 ← JSON / SSE
```

[OpenAI 的 Responses 结构](https://developers.openai.com/api/reference/resources/responses/methods/create) 允许缓存写入明细为对象。例如下面的模拟数据，部分客户端只接受数字，导致回答完成后解析失败。

```json
{
  "usage": {
    "input_tokens_details": {
      "cached_tokens": 20,
      "cache_write_tokens": 8,
      "cache_write_tokens_details": {"ttl_12h_tokens": 8}
    }
  }
}
```

代理在普通 JSON 的 `usage` 及流式事件的 `response.usage` 下，仅删除 `input_tokens_details.cache_write_tokens_details` 的非数字值。保留同级数字、总用量、回答、推理和工具参数。没有命中的事件原样转发。改写的 JSON 键顺序和空白可能变化。缓存时长细分将不再显示，OpenAI 端实际计费不受影响。

- 上游仅允许 `POST /v1/responses`、`POST /v1/responses/compact` 和 `GET /v1/models`，固定发往 OpenAI 官方 HTTPS 地址。除固定连接测试外，不转换普通 Chat Completions 对话。不支持任意目标、重定向或 WebSocket。
- 请求体上限 96 MiB，单个 JSON 响应或单个 SSE 事件上限 64 MiB。最多 8 个并发请求，等待上游响应头最长 5 分钟，单次上游请求最长 30 分钟。超限或中断可能导致任务失败。
- 本机 HTTP 段使用回环地址。代理在内存中接收并转发密钥和对话，不落盘、不写访问日志、不主动收集遥测；WorkBuddy 自己的密钥存储及日志策略仍然适用。请只在可信电脑上运行，并确认端口属于本程序。勿将端口共享至局域网或公网。
- 开发依据为 WorkBuddy AI 5.12.4 的 macOS 错误样本及模拟数据。自动化测试不使用真实密钥；Windows 客户端版本、模型权限和实际任务仍需在目标机验证。[GPT-6.2 Sol 模型说明](https://developers.openai.com/api/docs/models/gpt-6.2-sol)

## 可选命令与开发

使用 ZIP 的用户也可以在解压目录打开 PowerShell。

```powershell
.\workbuddy-local-proxy.exe -check
.\workbuddy-local-proxy.exe -port 18765 -no-browser
```

换端口后，WorkBuddy 地址同步改为 `http://127.0.0.1:18765/v1`。状态接口为 `GET /healthz`，只返回版本、本机代理端口、统计和最近的状态码/问题类别。命令行也可用 `-use-proxy` 交互选择，或用 `-proxy-port` 明确指定本机 HTTP 代理的端口号。

源码使用 Go 1.25+ 标准库。聊天代理可在 Windows、macOS 或 Linux 运行，生图凭据和生成确认使用 Windows 桌面功能。

```sh
go test ./...
go vet ./...
go build -trimpath -o workbuddy-local-proxy.exe .
```

macOS / Linux 可执行 `go test -race ./...` 及 `sh scripts/release.sh`，在 `dist/` 生成两种 Windows 架构的 ZIP 和校验值。贡献时请提供可复现的模拟数据和测试，勿提交真实凭据或会话内容。

发布维护者更新 `install.ps1` 时，需将版本号与两个架构的 SHA-256 一起更新到经过核验的公开发行包。安装器测试覆盖 Windows PowerShell 5.1 和 PowerShell 7。
