# WorkBuddy Local Proxy

[![CI](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml)
[![Windows installer](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml)
[![macOS](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/macos.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/macos.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-informational)](LICENSE)

**双击 WorkBuddy Proxy，同时使用 GPT、Gemini 对话和 OpenAI、Nano Banana 3 生图。** 一个窗口显示聊天代理、MCP 连接和复用状态。无需安装 Python 或 Node.js，桌面入口不会打开终端或浏览器。

[**下载 Windows x64 单文件 App（Intel / AMD）**](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/WorkBuddy-Proxy-x64.exe)　·　[**Windows ARM64 单文件 App**](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/WorkBuddy-Proxy-arm64.exe)

[**下载 Mac 版（Apple 芯片）**](https://github.com/maskerJT/workbuddy_local_proxy/releases/download/macos-v0.7.0/WorkBuddy-Proxy-macOS-arm64.zip)　·　[**下载 Mac 版（Intel）**](https://github.com/maskerJT/workbuddy_local_proxy/releases/download/macos-v0.7.0/WorkBuddy-Proxy-macOS-x64.zip)　·　[Mac 校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/download/macos-v0.7.0/SHA256SUMS.txt)

Mac 和 Windows 独立发版。Mac 用 `macos-v` 标签，Windows 沿用 GitHub 的 Latest。请按平台下载，勿混用更新包。本项目由社区独立维护。

## v0.7.0 快速设置

在 WorkBuddy「设置 → 模型 → 添加模型 → 自定义」中，按需添加一个或两个服务商。**原有 GPT 配置保留，Gemini 新建一条**。先双击代理，密钥只填在 WorkBuddy 的对应模型中。

| 选项 | OpenAI | Google AI Studio |
| --- | --- | --- |
| 接口地址 | `http://127.0.0.1:8765/v1` | `http://127.0.0.1:8765/gemini/v1` |
| 模型 ID 示例 | `gpt-6.3-astra` 或 `gpt-6.2-sol` | [`gemini-3.8-flash`](https://aistudio.google.com/docs/models/gemini-3.8-flash)，可换为项目可用的 Gemini 对话模型 |
| API Key | OpenAI 密钥 | [Google AI Studio 密钥](https://aistudio.google.com/api-keys) |
| OpenAI Responses API | **开启** | **关闭** |
| 自定义协议 | 关闭 | 关闭 |
| 工具调用 | 开启 | 开启 |
| 生图工具 | `openai_generate_image` | `gemini_generate_image` |

**使用 Nano Banana 3**　更新后在 WorkBuddy 重连原来的 `openai-images`，展开即可看到两个工具。若仍只看到一个，请重启 WorkBuddy，核对连接器指向新版桌面应用。旧命令行用户可重新运行安装脚本或点「复制配置」更新路径。只需启用希望使用的工具。

1. 在 WorkBuddy 新建对话，选 Gemini，发一句「只回复 OK」。等代理显示 Google 正在复用。连接测试不能替代普通对话。
2. 点击代理中的 Nano Banana 指令复制按钮，或把下面的文字发给支持工具调用的对话。也可切回 GPT 再调用，生图走 Google。若两家都要生图，每次重启代理后用各自的模型各聊一句。
3. 确认服务商和提示词后生成，点「打开图片文件夹」取图。每次提交一个请求，成功保存一张 PNG。工具不会自行重试或切换服务商。

> 先查找 openai-images 下的工具，只调用一次 gemini_generate_image，生成一张横版水彩雪山日出图并返回路径。失败就停止，不重试，不用内置 ImageGen 或其他生图工具。

**费用和授权**　两家密钥仅在代理内存中分开复用。聊天按所选模型、图片按所调用工具分别计费。Google AI Ultra 用户请在[开发者权益页](https://me.developers.google.com/benefits)核对抵扣金是否已应用到密钥所属项目的结算账户，超额可能扣费。[Google 计费说明](https://aistudio.google.com/docs/billing) · [Nano Banana 3 模型说明](https://aistudio.google.com/docs/models/gemini-nano-banana-3)

从旧版首次升级至 v0.7.0 后恢复每次确认。若希望免确认，请重新选择一次，选择对两家都生效。Gemini 始终跟随 WorkBuddy，固定 GPT 不影响它。[常见问题与完整路径](docs/chat.md) · [MCP 排查](docs/images.md)

![Windows 桌面版显示 GPT、Gemini 对话和 OpenAI、Nano Banana 生图工具](docs/desktop.png)

*上图为 Windows v0.7.0 自动化测试窗口，使用模拟客户端完成握手，未执行付费请求。*

## 在 GPT-6.3 Astra 和 GPT-6.2 Sol 之间切换

**默认跟随 WorkBuddy。** 已经配置好 Sol，想直接试 Astra 时，可保留原配置，按下表临时固定模型后新建对话。请确认 OpenAI 项目有目标模型的权限。

| 平台 | 本次固定模型 | 恢复跟随 |
| --- | --- | --- |
| Windows v0.7.0 | 在模型下拉框选 `gpt-6.3-astra` 或 `gpt-6.2-sol` 并确认 | 选回第一项「跟随 WorkBuddy」即可立即解除 |
| Mac v0.7.0 | 选择模型，勾选「固定使用」并确认 | 取消勾选「固定使用」 |

Windows v0.5.0 及以上（含 v0.6.0）可点右上角「检查更新」升级，无需先卸载。Mac v0.5.1 及以上点「检查并更新」。

**按对话选模型**　保持「跟随 WorkBuddy」，在 WorkBuddy 的模型设置中分别添加自定义模型，新建对话时选择。Windows 上的「复制 Sol」「复制 Astra」只复制模型 ID，不改变当前选择。

| 设置 | 填写内容 |
| --- | --- |
| 模型名称和 ID | `gpt-6.3-astra` 或 `gpt-6.2-sol`，每个模型单独添加 |
| 地址 | `http://127.0.0.1:8765/v1` |
| API Key | 在 WorkBuddy 中填写自己的 OpenAI 密钥 |
| 接口 | 开启 OpenAI Responses API，关闭自定义协议 |
| 能力 | 开启工具调用、图片输入和推理，建议先用 Medium |

固定后，通过代理发给这两个 ID 的后续对话和上下文压缩请求都会使用指定模型。WorkBuddy 里可能仍显示原来的名称，实际费用可能不同。重启代理后恢复跟随。其他模型、旧式连接测试和生图 MCP 保持原有设置。代理不会自动更换密钥或在调用失败后切换模型。[Astra 模型说明](https://developers.openai.com/api/docs/models/gpt-6.3-astra)

**Windows 从 v0.4.1 或更早的版本升级**　旧版没有更新按钮。先退出 WorkBuddy 和代理，下载上方对应的 EXE 放回原目录，保留原文件名。已通过 PowerShell 安装的用户可以重新运行下方安装命令。

## macOS 桌面版

支持 macOS 13 或更新版本。在「关于本机」查看芯片类型，下载对应的 ZIP 并解压，或按[构建说明](packaging/macos/README.md)自行编译。应用采用本机临时签名，未做 Apple 公证。请核对下载来源和 SHA-256。认准绿色猫脸左上角的金色钥匙。将 `WorkBuddy Proxy.app` 放入个人应用程序目录，之后在固定位置双击。首次打开时会显示代理主窗口，同时在后台打开已安装的 WorkBuddy。关闭窗口后仍可转发请求，点 Dock 图标或重新双击应用可找回主窗口，按 `⌘Q` 退出。无需登录启动项。

**Mac 更新**　v0.5.1 起，点击「检查并更新」即可查询本机架构适用的 [Mac 正式版](https://github.com/maskerJT/workbuddy_local_proxy/releases/tag/macos-v0.7.0)。确认后自动下载、校验、原位安装并重启。若有正在处理的请求，本次不会替换。原 v0.5.0 试用版需要手动升级一次。重启后请先聊一句恢复内存密钥复用。

在 WorkBuddy 自定义模型中使用 `http://127.0.0.1:8765/v1` 和 `gpt-6.3-astra` 或 `gpt-6.2-sol`，开启 Responses API 与工具调用。密钥只填写在 WorkBuddy 内。已有相同配置可以直接沿用。点击「接入生图」，以客户端显示的路径选择 `~/.workbuddy-ai/mcp.json` 或 `~/.workbuddy/mcp.json`。英文版 WorkBuddy AI 的入口为 **Experts · Skills · Connectors → Connectors → Custom connectors**。检查 `openai-images` 指向刚安装的应用后，再点击 Trust 并启用。

启动后先用自定义模型成功对话一次，再复制对应的生图指令，粘贴到聊天框并补充描述。生图使用相应服务商的 API 额度，默认每次确认，图片保存到 `~/WorkBuddy Images`。关闭复用会清除内存中的密钥，Mac 版此时暂停生图。「已配置」指配置文件中的命令与本应用匹配，客户端完成握手时显示「已连接」，空闲释放连接后可以回到「已配置」。

<details>
<summary>查看 Mac v0.5.1 的生图 MCP 连接示例（v0.6.0 已加入模型下拉框）</summary>

![Mac 旧版主窗口在独立测试客户端握手期间的状态，未调用付费接口](docs/desktop-macos.png)

</details>

## 主页上的新选项

**Windows 检查更新**　点击后只查询本项目的 [GitHub 最新正式版](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)。看到版本和下载大小，确认后才下载。程序会核对文件大小、SHA-256 和版本并执行离线自检，通过后在原路径替换桌面应用并自动重启。MCP 配置与快捷方式不变。重启后请重新聊一句以复用密钥。不会定时检查或更新命令行工具。

**生图确认**　选择要使用的方式。密钥复用和生图确认可以分别设置。

| 选项 | 何时需要确认 |
| --- | --- |
| 每次确认（默认） | 每次生图前显示提示词与画幅，确认后才提交 |
| 本次免确认 | 本次启动期间直接提交，退出或更新重启后恢复每次确认 |
| 始终免确认 | 为当前系统用户保存选择，重启仍有效。选择其他方式即可取消 |

**免确认仍会产生相应的 API 费用。** 启用时会先提醒一次。启用后，所有通过此桌面应用提交的生图请求都可直接发送完整提示词，包括自动重试。仅在信任调用方时使用。WorkBuddy 自身的工具授权仍然有效。

## Windows 首次使用（以 GPT 为例）

1. 把下载的 EXE 放到固定文件夹，保留文件名。关闭旧版聊天代理，双击新版。已有 TUN 保持开启即可。应用会尝试打开 WorkBuddy。右上角「打开 WorkBuddy」可唤起已有窗口，也会从桌面或开始菜单快捷方式查找自定义安装位置（如 D 盘）。若仍找不到，按提示选择安装目录里的 `WorkBuddy.exe` 或 `WorkBuddy AI.exe`，代理会记住路径。
2. 核对提示中的配置路径，确认添加生图工具。应用只会在当前用户的 [WorkBuddy MCP 配置](https://www.codebuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/MCP-Guide) 里新增缺失的 `openai-images`。应用会识别 `.workbuddy-ai` 和 `.workbuddy`。同时存在两个目录或无法判断时，按客户端「添加 MCP 服务器」显示的文件路径选择。原有配置不会被覆盖。旧版连接器指向其他目录时，请点「复制配置」，在 WorkBuddy 更新原连接器，必要时重启客户端。
3. 在 WorkBuddy 的自定义模型里填 `http://127.0.0.1:8765/v1`、所选模型 ID 和自己的 OpenAI API Key。打开 **OpenAI Responses API** 和工具调用，关闭自定义协议。原来已经能聊天的用户保留原设置。
4. 在 WorkBuddy 中信任并启用 `openai-images`。Windows 中文版 5.13.1 和 5.13.2 的入口为「发现 → 插件 → 我的 → 添加 → 自定义连接器」。如果列表没有它，点「添加 MCP」核对路径和配置。已有正确条目时可以只调整缩进，点「保存」后返回列表。确认 EXE 路径可信，再点「信任」。展开后可启用 `openai_generate_image` 和 `gemini_generate_image`。
5. 新建本地对话，选择该模型，先发一句“只回复 OK”。确认代理已开始复用聊天密钥后，就可以发下面的指令。

> 只调用一次 openai_generate_image，生成一张横版水彩雪山日出图，返回文件路径。失败就停止，不自动重试，不使用内置 ImageGen。

**密钥只填在 WorkBuddy。** App 每次启动默认开启本次复用，从经本机转发的普通对话中按服务商分别取得密钥，仅保留在主进程内存中。关闭复用或退出即清除，切换密钥时暂停。单独测试连接不会启用生图。生图需要图像模型权限，默认每次确认，会使用 API 额度。遇到 WorkBuddy 内置 ImageGen 的积分提示，请拒绝。

**WorkBuddy 绿灯且已启用所需工具 时，空闲不必重连。** Windows v0.7.0 的「已配置」表示配置匹配，「已连接」表示当前会话已完成握手。WorkBuddy 按需释放会话后，代理可显示「已握手」。点「检测 MCP」可离线验证本机程序的握手和工具列表，不消耗额度，也不验证 WorkBuddy 授权或 API 密钥。

以后双击 App，保持窗口运行即可。图片保存在 `%USERPROFILE%\WorkBuddy Images`。

[聊天配置与错误排查](docs/chat.md) · [生图权限、密钥复用和独立模式](docs/images.md) · [版本及 SHA-256 校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)。发布文件未做代码签名。

## Windows 安装桌面快捷方式和命令行

在 Windows PowerShell 5.1 或 PowerShell 7 中运行下面一行。它会下载并执行[本项目的安装脚本](install.ps1)，请先确认信任该来源。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1)))
```

脚本会选择 x64 或 ARM64，检查发布包的 SHA-256，并运行离线自检。安装到 `%LOCALAPPDATA%\Programs\WorkBuddyLocalProxy\bin`，仅更新当前用户的 PATH，并尝试创建桌面快捷方式 **WorkBuddy Local Proxy**。不会自动启动代理、读取密钥或修改 WorkBuddy 配置。

也可以直接下载 [Windows x64（Intel / AMD）](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-amd64.zip) 或 [Windows ARM64（骁龙等）](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-arm64.zip)。发行包未做代码签名，可核对[校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)。完整解压后按 `START-HERE.txt` 操作。

安装后请双击桌面 **WorkBuddy Local Proxy**。手动解压 ZIP 的用户双击 **`WorkBuddy Proxy.exe`**。旧版 `workbuddy-local-proxy.exe` 和下列命令行入口保留原有独立模式，单独启动聊天代理时不会开启密钥复用。

## 常用操作

| 操作 | 命令 |
| --- | --- |
| 启动独立聊天代理 | `wbproxy start` |
| 设置独立生图密钥 | `wbproxy images` |
| 离线检查聊天和生图 | `wbproxy check` |
| 查看帮助或版本 | `wbproxy help`、`wbproxy version` |
| 通过可信的本机 HTTP 代理启动聊天 | `wbproxy proxy` |
| 自选端口且不打开浏览器 | `wbproxy start --port 18765 --no-browser`，同步修改 WorkBuddy 地址 |
| 查看状态页 | `wbproxy status`，自选端口时加 `--port 18765` |
| 再次显示连接器配置 | `wbproxy image-config` |
| 删除生图凭据 | `wbproxy remove-key`，输入 Y 确认 |

**同时更新命令行和桌面版**时先退出 App、停止旧代理并断开对应连接器，再运行安装命令。既有手动解压目录不受影响。切换安装目录时，请更新连接器指向的路径。

**卸载**前先退出 App、停止代理并在 WorkBuddy 中移除连接器。需要删除生图凭据时先执行 `wbproxy remove-key`。以下命令会卸载程序、移除安装器创建且未经修改的桌面快捷方式和 PATH 项，保留图片、凭据及生图确认偏好。如需清除「始终免确认」，请先在 App 中选「每次确认」。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1))) -Uninstall
```

独立社区项目，与腾讯、OpenAI 和 Google 无隶属关系。[架构与开发指南](docs/development.md) · [MIT 许可](LICENSE)
