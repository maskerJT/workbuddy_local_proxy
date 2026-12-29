# 在 WorkBuddy 中使用 Gemini 和 GPT

## Gemini 对话

在 WorkBuddy 选择自定义模型，地址用 `http://127.0.0.1:8765/gemini/v1`，模型名可用 `gemini-3.8-flash` 或 [Google 提供的其他 Gemini 对话模型](https://aistudio.google.com/docs/models)。在此配置中填写 [AI Studio API Key](https://aistudio.google.com/api-keys)，开启工具调用，关闭 **Responses API** 和 **自定义协议**。模型 ID 以 `gemini-` 开头，勿附加 `models/`。切换或固定 GPT 不会覆盖 Gemini。

**直接连接 Google**　把地址改为 `https://generativelanguage.googleapis.com/v1beta/openai/`，保持 Responses API 和自定义协议关闭，开启工具调用。直连不会经过本机聊天代理。如需 Nano Banana，先在桌面应用的[密钥来源](images.md#密钥来源)中授权 Google 使用该模型的密钥，即可跳过首次聊天。使用上面的本机地址时，聊天仍需代理运行。

若使用代理且客户端要求完整路径，开启自定义协议，地址改成 `http://127.0.0.1:8765/gemini/v1/chat/completions`，保持 Responses API 关闭。代理连接 [Google 官方兼容接口](https://aistudio.google.com/docs/openai)。保存后新建对话，选中 Gemini，发一句「只回复 OK」。成功后桌面版会显示 Google 密钥复用状态，可继续用 [Nano Banana 生图](images.md)。

- 连接测试会使用 API 额度。单条固定的 1 token 测试以最多 128 tokens 发送，不触发生图密钥复用。
- 400 或 404 时检查模型名、地址、协议及工具历史。若旧对话缺失工具签名，请新建对话。401 或 403 时核对 Google 密钥、项目访问权限和地区。429 时查看 [AI Studio](https://aistudio.google.com/) 中的项目限额和余额。
- 遇到 502 时，点桌面版「检测网络」。它分别检查 Google 和 OpenAI，不发送密钥。「可达」仅表示网络连通，未验证密钥、模型权限或额度。命令行状态页仅检查 OpenAI。

**Gemini 对话正常却显示「Google 响应异常」**　旧版检测时，无密钥访问 `/v1beta/openai/models` 可能收到 HTTP 404，导致误报。v0.7.2 改用无密钥的 `GET /v1beta/models` 检测 Google。此改动仅影响网络检测，WorkBuddy 的对话、模型列表查询、鉴权和生图流程保持不变。

## GPT 对话

如果回答已经显示，任务结束时却弹出 `Custom model error · 10000`，请核对日志中的 `inputTokensDetails`、`cache_write_tokens_details` 和 `expected number, received object`。本程序处理这类用量明细解析错误。其他原因也会触发 10000。

### 首次配置 GPT

**未单独授权模型时，桌面版默认开启[本次密钥复用](images.md#本次复用的范围)**。符合条件的聊天密钥会暂存在主进程内存中，供生图使用。只想聊天时可跳过添加生图连接器。点击「关闭复用」会撤销已保存的两家模型授权，并关闭本次对话复用。原命令行聊天代理不保留生图用的密钥。

1. 在运行 WorkBuddy 的 Windows 电脑上双击桌面快捷方式 **WorkBuddy Local Proxy**。使用 ZIP 时，请完整解压到固定目录，双击 **`WorkBuddy Proxy.exe`**。等窗口显示本机聊天服务已启动。若 WorkBuddy 没有打开，请点右上角「打开 WorkBuddy」。代理会尝试唤起已有窗口并查找桌面和开始菜单快捷方式。如果仍找不到，按提示选择安装目录里的 `WorkBuddy.exe` 或 `WorkBuddy AI.exe`，代理会记住路径。
2. 在 GPT 行点「复制地址」，在「GPT 模型」下拉框中选 Sol 或 Astra 并点「复制模型」取得模型 ID，在 WorkBuddy 的「设置 → 模型」添加自定义模型。已使用 OpenAI Responses API 且关闭自定义协议的用户，只需把原来的 `https://api.openai.com/v1` 改成下表地址。
3. 保存后新建任务，让代理的「固定使用」保持未勾选，在 WorkBuddy 选中自定义模型，发送“只回复 23 加 19 的结果，不用工具”。检查转发次数是否增加，是否收到 42，以及任务结束时是否仍有报错。真实对话会消耗 OpenAI API 额度。

| WorkBuddy 选项 | 设置 |
| --- | --- |
| 提供商 Provider | 自定义 Custom |
| 地址 Endpoint | `http://127.0.0.1:8765/v1` |
| 模型名 Model Name | `gpt-6.2-sol` 或 `gpt-6.3-astra`，需要相应的模型权限 |
| API Key | 只在 WorkBuddy 的模型设置中填写自己的 OpenAI API Key |
| OpenAI Responses API | **开启** |
| 自定义协议 Custom Protocol | **关闭**，由客户端追加路径 |
| 工具调用、图片输入、推理 | 按需开启。要使用[生图连接器](images.md)，请开启工具调用 |
| 输入和输出上限 | 保持默认 |

如果客户端要求填写完整路径，可保持 Responses API 开启，开启自定义协议，改填 `http://127.0.0.1:8765/v1/responses`。最终请求应为 `POST /v1/responses`。找不到 Responses API 开关时请检查客户端版本及 [WorkBuddy 模型设置](https://www.workbuddy.ai/docs/zh/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/Model-Configuration)。仅改地址无法转换普通 Chat Completions 对话。

**临时固定 GPT**　Mac 和 Windows 默认跟随 WorkBuddy。未勾选时下拉框只决定要复制的名称。勾选「固定使用」并确认后，发往 Sol 和 Astra 的请求都使用所选模型，费用可能变化。固定期间换模型需要再次确认。取消勾选会立即恢复跟随，保留下拉框中的选择。

**后台运行**　Windows 关闭窗口后可单击托盘图标或再次双击应用恢复，右键托盘图标选择退出，或在主窗口按 `Ctrl+Q`。若托盘不可用，关闭窗口会退出。Mac 关闭窗口后可从 Dock 或菜单栏恢复，按 `⌘Q` 退出。后台运行期间保留本次固定模型和密钥复用。停用代理前请把模型地址改回原值。

## 看懂连接测试和转发状态

桌面窗口可查看聊天状态。需要详细统计时，可以手动打开[本机状态页](http://127.0.0.1:8765/)。状态页每 3 秒更新，重启程序后统计清零。转发次数包含连接测试，修正次数按实际改写的 JSON 响应或流式事件累计。

- **本机状态页的 OpenAI 网络检测** 只向 `https://api.openai.com/v1/models` 发送一次无密钥的 GET 请求，不调用模型。收到 401 通常表示已经到达认证入口。
- **WorkBuddy 的 GPT 连接测试** 可能使用 Chat Completions 格式。代理仅对固定单条 `Reply with OK.`、上限 1 token 的测试做兼容转换。每次会向所选模型发送一次真实 Responses 请求，设置 `store: false`，输出最多 128 个 token（含推理），消耗 API 额度。只有收到已完成且带文本的响应才返回成功。测试不会触发生图密钥复用。
- **新建任务发送普通对话** 可以验证整条链路。HTTP 200 只表明已收到成功响应头，流式任务仍可能中断。正常完成而修正为 0，通常是这次没有需要处理的用量明细。

## 遇到 502 或无法连接 OpenAI

先在桌面窗口检测网络。若仍报错，可打开[本机状态页](http://127.0.0.1:8765/)查看具体提示。桌面应用按系统路由连接 OpenAI。使用 VPN 或 TUN 时，请确认它覆盖本程序。证书错误请检查系统时间和网络，保留证书验证。

若需要明确指定本机 HTTP 代理端口，可使用原命令行方式。

1. 退出桌面应用，避免重复占用 8765。启动 `wbproxy proxy` 或双击 ZIP 中的 `Start-with-proxy.cmd`。
2. 核对 Windows 手动代理设置中检测到的端口，或填写可信网络软件的 HTTP / Mixed 端口。只输入数字，不要填写 API Key 或 8765。
3. 保持控制台运行，检查状态页的「当前线路」并再次检测网络。WorkBuddy 中的地址和密钥无需更改。这种启动方式不提供桌面版的本次密钥复用。生图如也需要指定代理，请看[独立生图设置](images.md#使用独立生图密钥)。

仅交互选择代理时会读取 Windows 手动代理设置，不修改系统设置。支持 `127.0.0.1` 上无需额外认证、支持 HTTPS CONNECT 的 HTTP 代理。程序不扫描端口，不读取环境代理，不支持纯 SOCKS、远程代理或 PAC 脚本。指定代理失败后不会自动改为直连。

## 其他常见问题

| 现象 | 处理方法 |
| --- | --- |
| 想保留原来的控制台 | 使用 `wbproxy start` 或双击 `workbuddy-local-proxy.exe`。控制台模式默认打开本机状态页，按 Ctrl+C 停止服务 |
| 端口已占用 | 检查旧窗口是否仍在运行。无法确认端口归属时不要发送密钥。命令行可用 `wbproxy start --port 18765` 并同步修改 WorkBuddy 地址 |
| 转发次数为 0 | 确认自定义模型已选中，新建任务。地址使用 `127.0.0.1`。本地拦截的错误路径不计入转发次数 |
| 连接测试失败或提示 Chat Completions | 核对 Responses 开关和最终路径，避免重复追加 `/v1/responses`。用新任务核验正式对话 |
| 对话返回 401 / 403 | 检查密钥、项目和模型权限。代理也会拒绝来自浏览器网页的模型请求及 Host 不匹配的请求 |
| 429 | 检查 API 额度和速率限制 |
| 仍有 10000 | 核对所用模型及具体错误字段。反馈时请隐藏密钥、账户资料、请求体和完整日志 |
