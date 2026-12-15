# 在 WorkBuddy 中用 OpenAI API 生图

Windows 版通过本地 MCP 连接器 `openai-images` 提供工具 `openai_generate_image`。需要支持本地 stdio 连接器和工具调用的 WorkBuddy，以及有图像模型权限的 OpenAI API Key。每次生成一张 PNG，使用 OpenAI API 额度。

## 第一次使用

1. 双击 **WorkBuddy Local Proxy** 桌面快捷方式或解压目录里的 **`WorkBuddy Proxy.exe`**。核对弹窗中的配置路径后同意添加。程序只在所选 [WorkBuddy 用户级配置](https://www.codebuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/MCP-Guide) 中新增缺失的 `openai-images`，保留已有连接器。该连接器可跨项目使用。
2. 桌面版每次启动默认开启 **本次复用**。按[聊天配置](chat.md)把 API Key 填在 WorkBuddy 的模型设置里。选中这个自定义模型，新建任务，先发一句“只回复你好，不用工具”，等窗口显示「正在复用本次聊天密钥」。之前的对话和点击「连接测试」都不能代替这一步。
3. 在 WorkBuddy 中启用该连接器和工具调用。Windows 中文版 5.13.1 可从「发现 → 插件 → 我的 → 添加 → 自定义连接器」打开 MCP 服务管理。若配置已写入但列表里没有，点「添加 MCP」，核对 EXE 路径和参数，调整缩进后保存并返回列表，确认来源可信再点「信任」。展开 `openai-images`，核对 `openai_generate_image` 已启用。WorkBuddy 会按需启动 `-image-mcp` 子进程。桌面应用分别显示配置和 MCP 握手状态。只有完成握手的会话才显示已连接。查看工具列表不调用生图接口。
4. 在本地对话中发送下面的请求。在默认的「每次确认」模式下，核对工具名及 Windows 弹窗中的模型、提示词预览和画幅。首次可以选“否”演练，此时不会提交生图请求。若另有 WorkBuddy 内置 ImageGen 的扣积分提示，请拒绝。

> 只调用一次 openai_generate_image，生成一张横版水彩雪山日出图，返回文件路径。如果工具不可用或失败，请停止，不要自动重试或使用内置 ImageGen。

生成后可从桌面应用打开图片目录，也可在文件资源管理器中打开 **`%USERPROFILE%\WorkBuddy Images`** 取图。工具只向对话返回文件绝对路径，其中可能含 Windows 用户名。

### 核对配置目录

v0.4.1 起会检查当前 Windows 用户主目录下的两个目录。若只有一个，启动时自动选中它。若两个都有或无法判断，按 WorkBuddy 的「添加 MCP 服务器」页面中显示的路径选择。点「检查配置」也可以重新选择。

| 客户端显示的文件路径 | 目录选择框中的选项 |
| --- | --- |
| `%USERPROFILE%\.workbuddy-ai\mcp.json` | 是，WorkBuddy AI |
| `%USERPROFILE%\.workbuddy\mcp.json` | 否，WorkBuddy |
| 不确定或都不匹配 | 取消，不写入 |

选择目录后，若缺少连接器，仍需确认一次添加操作。v0.4.0 只检查了 `.workbuddy`，升级后可在正确的目录补充配置，无需删除旧文件。只在一个目录添加，不把其他工具或凭据复制到另一个目录。重启 WorkBuddy 后检查 MCP 状态。

### 如果没有自动添加

先前跳过授权时，可点「接入生图」重新操作。遇到同名配置冲突时，程序会保留原配置。用桌面应用的复制配置按钮取得不含密钥的 JSON，在 WorkBuddy 的 MCP 设置中合并 `mcpServers` 下的 `openai-images` 项，或通过自定义连接器导入。已有其他连接器时，请保留它们。分栏设置可按 JSON 填写本地 stdio、程序完整路径和参数 `-image-mcp`，无需环境变量。保存并启用后重新连接，必要时重启 WorkBuddy。移动安装目录后请更新路径。

## 本次复用的范围

- 复用开启期间，代理从经本机转发的普通 `POST /v1/responses` 请求中暂存适用的密钥。上游须返回 HTTP 200 且响应类型为 JSON 或 SSE。判断依据是响应头，后续流式输出仍可能中断。连接测试、错误响应、指定 `OpenAI-Organization` 或 `OpenAI-Project` 的请求不参与复用。
- 复用的密钥仅保存在桌面主进程内存中。点「关闭复用」会清空临时密钥并切回独立模式。退出应用也会清空密钥。检测到另一把符合条件的密钥时，复用会暂停。确认要使用的账号后，点「开启复用」并再发一句普通对话。
- 复用不会读取 WorkBuddy 的密钥配置，也不会把密钥写入 MCP 配置。请只在可信电脑上使用，避免其他客户端共用同一个代理。付费生图默认逐次弹窗确认。聊天成功后仍需具备图像模型权限和可用额度。

## 生图确认

- **每次确认**是默认选项。点击「否」即取消本次请求。调整选项不会替你批准之前已弹出的确认框。
- **本次免确认**在退出或更新重启后失效。最小化不算退出。如果原先选了「始终免确认」，切换到本次免确认也会清除原先的长期选择。
- **始终免确认**为当前 Windows 用户保存，适用于该用户运行的新版桌面程序。恢复「每次确认」即可取消。卸载程序不会自动清除此偏好。
- 任一免确认选项都需要先在桌面应用确认一次。之后所有通过该应用处理的生图请求都可直接发送完整提示词并产生费用，包括自动化任务和重试。设置不控制 WorkBuddy 自己的授权提示。脱离桌面应用独立运行的命令行连接器及显式指定代理端口的连接器仍会逐次确认。

## 使用独立生图密钥

要固定使用独立密钥，请在桌面应用每次启动后关闭复用，或单独使用命令行模式。

1. 关闭本次复用，运行 `wbproxy images` 或双击 `Setup-Images.cmd`。在向导中粘贴独立 API Key 并按回车，输入不回显。向导将密钥保存在当前用户 Windows 凭据管理器的 `WorkBuddyLocalProxy/OpenAIImages`，并复制不含密钥的配置。不要把密钥写入聊天、命令行或连接器 JSON。
2. 桌面默认连接器可使用已保存的独立凭据。若需要命令行独立运行，可按向导提供的 EXE 路径导入配置。`wbproxy image-config` 只打印配置。需要指定代理时运行 `wbproxy images --proxy-port 7890` 并重新导入，替换为实际的本机 HTTP 端口。显式指定端口的 MCP 始终使用独立凭据，不参与本次复用。
3. 更换密钥时重新运行向导。要移除独立凭据，执行 `wbproxy remove-key` 或双击 `Remove-Images-Key.cmd` 并确认。这会保留已生成的图片、连接器及 OpenAI 端密钥。彻底停用时还需在 WorkBuddy 中禁用或删除连接器。

## 计费和排查

工具仅支持文生图。通过当前确认策略后向 [OpenAI Images API](https://developers.openai.com/api/docs/guides/image-generation) 提交完整提示词，最长 4000 字符，弹窗最多预览 220 个字符。模型为 `gpt-image-2.5-flare`，质量 `medium`。支持方形 `square`（默认 1024×1024）、横版 `landscape`（1536×1024）和竖版 `portrait`（1024×1536）。

| 现象 | 处理方法 |
| --- | --- |
| 已配置但未连接 | 检查 EXE 路径、连接器是否启用，重新连接或新建本地任务。指定代理端口的独立会话请在 WorkBuddy 中查看状态 |
| 已连接但还在等密钥 | 保持桌面程序运行，确认复用已开启，用自定义模型发送普通对话，或改用独立凭据 |
| 401 / 403 / 429 | 核对当前使用的密钥、项目图像权限、组织验证、API 额度和速率限制 |
| 网络不通 | 桌面应用使用系统路由或 TUN。需要本机 HTTP 代理时使用上方独立设置 |
| 超时、取消或保存失败 | 请求提交后仍可能计费，重试前检查图片目录和 [OpenAI 用量](https://platform.openai.com/usage)。生图 HTTP 请求最长等待 4 分钟，客户端可能提前超时 |

本工具无法改变 WorkBuddy 的选工具和计费逻辑。对话、内置工具及其他服务可能单独计费，请核对 [WorkBuddy 积分明细](https://www.workbuddy.cn/docs/workbuddy/Usage)。
