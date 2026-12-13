# 用自己的 OpenAI API 生图

**Windows 桌面版可选功能，从 v0.2.0 开始提供。** 通过本地 MCP 连接器 `openai-images` 提供 `openai_generate_image`。每次生成一张 PNG，使用你的 OpenAI API 额度。需要能访问图像模型的 OpenAI API Key 和支持本地 stdio 连接器的 WorkBuddy 版本。

1. **打开配置向导**。命令行用户运行 `wbproxy images`，ZIP 用户解压到固定目录后双击 `Setup-Images.cmd`。仅在向导黑色窗口中粘贴自己的 OpenAI API Key，按回车。输入不会显示。向导将凭据保存在当前用户的 Windows 凭据管理器中，并把**不含密钥**的 MCP 配置复制到剪贴板。请确认看到“已复制”，或手动复制向导显示的整段 JSON。不要把密钥粘贴到聊天、连接器或网页中。
2. **添加连接器**。打开 WorkBuddy → 连接器 → [自定义连接器](https://www.workbuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/Connector)，选择本地 MCP / stdio，粘贴 JSON 并保存、启用。如果界面分栏填写，名称为 `openai-images`，命令为向导显示的 EXE 完整路径，参数为 `-image-mcp`，不填环境变量。工具列表出现 `openai_generate_image` 即表示连接成功。安装和列出工具不调用生图接口。
3. **新建本地对话**。选一个支持工具调用的模型，启用这个连接器。发送下面这句话。检查工具名称，只在本机「WorkBuddy Local Proxy · 确认 OpenAI 生图」弹窗中核对提示词、模型和画幅后决定是否生成。若 WorkBuddy 另弹内置 ImageGen 的扣积分提示，请拒绝。

> 只调用一次 openai_generate_image，生成一张横版水彩雪山日出图，返回文件路径。如果工具不可用或失败，请停止，不要自动重试或使用内置 ImageGen。

**取图**　在文件资源管理器的地址栏粘贴 `%USERPROFILE%\WorkBuddy Images`。工具返回新文件的绝对路径，不把图片字节回传给聊天模型。首次使用可在本机确认框选“否”验证流程，此时不会提交生图请求。

## 生图的计费和权限

- 本工具调用 [OpenAI Images API](https://developers.openai.com/api/docs/guides/image-generation) 的 `POST /v1/images/generations`，默认模型 `gpt-image-2.5-flare`，质量 `medium`。提示词最长 4000 字符。画幅 `shape` 可以是方形 `square`（默认 1024×1024）、横版 `landscape`（1536×1024）或竖版 `portrait`（1024×1536）。仅支持文生图。
- 每次点击“是”才向 OpenAI 提交一次生图请求。工具不调用 WorkBuddy 内置 ImageGen，不更改 WorkBuddy 选工具或计费的逻辑。其他模型和工具仍可能单独计费。请核对 [OpenAI API 用量](https://platform.openai.com/usage) 和 [WorkBuddy 积分明细](https://www.workbuddy.cn/docs/workbuddy/Usage)。超时、取消已提交的请求或保存失败时，仍有产生费用的可能。
- 工具只接受提示词和画幅。程序会将完整的生图提示词发送给 OpenAI。确认弹窗最多预览 220 个字符，避免在描述中包含敏感信息。程序不记录提示词和密钥日志。WorkBuddy 会收到本机路径，可能含 Windows 用户名。
- 生图进程独立使用 Windows 凭据 `WorkBuddyLocalProxy/OpenAIImages`，不会读取聊天模型配置，不新增 HTTP 监听端口，也不计入聊天代理状态页。请仅在可信的 Windows 账户下使用。向导更新剪贴板时不会清除已有剪贴板历史。
- 手动更换密钥时重新运行向导。移动目录后重新运行向导，按回车复用现有凭据，再更新连接器的路径。停用时先删除 WorkBuddy 中的连接器，执行 `wbproxy remove-key` 或双击 `Remove-Images-Key.cmd` 移除凭据。此操作保留图片和聊天配置，OpenAI 端的 Key 仍然有效。

## 生图故障排查

| 现象 | 处理方法 |
| --- | --- |
| 没有发现工具 | 确认完整解压、EXE 路径有效、连接器已启用。新建本地对话，检查模型开启了工具调用 |
| 弹出 WorkBuddy 积分提示 | 拒绝内置 ImageGen，明确指定 `openai_generate_image`。本工具无法替换内置工具 |
| 401 / 403 / 429 | 分别核对生图密钥、项目权限与组织验证、API 额度与速率限制 |
| 网络连接失败 | 使用已生效的系统路由或 TUN。若需要本机 HTTP 代理，运行下方的带端口向导并重新导入配置 |
| 等待超时 | 查看图片目录与 API 用量后再决定是否重试。HTTP 请求最长等待 4 分钟，客户端可能提前超时 |

使用命令行安装后可在 PowerShell 运行下面的命令。第一条仅显示无密钥的配置。第二条中的 7890 是示例，请改为你信任的本机 HTTP 代理实际端口。已使用 TUN 的用户无需指定端口。

```powershell
wbproxy image-config
wbproxy images --proxy-port 7890
```
