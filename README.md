# WorkBuddy Local Proxy

[![CI](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml)
[![Windows installer](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-informational)](LICENSE)

**双击一个 Windows App，同时使用 GPT 对话和 OpenAI 生图。** 一个窗口显示聊天代理、MCP 连接和复用状态。无需安装 Python 或 Node.js，桌面入口不会打开终端或浏览器。

[**下载 Windows x64 单文件 App（Intel / AMD）**](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/WorkBuddy-Proxy-x64.exe)　·　[**Windows ARM64 单文件 App**](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/WorkBuddy-Proxy-arm64.exe)

![Windows 桌面版同时显示 GPT 对话和生图 MCP 状态](docs/desktop.png)

*上图为 Windows 自动化测试窗口，使用模拟客户端完成握手，未执行付费请求。*

**升级到 [v0.4.1](https://github.com/maskerJT/workbuddy_local_proxy/releases/tag/v0.4.1) 或更新版**　先退出旧版并断开本工具的连接器，把新版放回原位置。新旧文件名相同，请在窗口左上角核对版本号。若生图仍未连接，点「检查配置」或「接入生图」。目录选择框中「是」对应 `.workbuddy-ai`，「否」对应 `.workbuddy`，「取消」不更改配置。添加后重新打开 WorkBuddy。

## 首次使用

1. 把下载的 EXE 放到固定文件夹，保留文件名。关闭旧版聊天代理，双击新版。已有 TUN 保持开启即可。应用会尝试打开本机 WorkBuddy，找不到时请手动打开。
2. 核对提示中的配置路径，确认添加生图工具。应用只会在当前用户的 [WorkBuddy MCP 配置](https://www.codebuddy.cn/docs/workbuddy/From-Beginner-to-Expert-Guide/Function-Description/MCP-Guide) 里新增缺失的 `openai-images`。应用会识别 `.workbuddy-ai` 和 `.workbuddy`。同时存在两个目录或无法判断时，按客户端「添加 MCP 服务器」显示的文件路径选择。原有配置不会被覆盖。旧版连接器指向其他目录时，请点「复制配置」，在 WorkBuddy 更新原连接器，必要时重启客户端。
3. 在 WorkBuddy 的自定义模型里填 `http://127.0.0.1:8765/v1`、`gpt-6.2-sol` 和自己的 OpenAI API Key。打开 **OpenAI Responses API** 和工具调用，关闭自定义协议。原来已经能聊天的用户保留原设置。
4. 新建本地对话，选择该模型并启用连接器，先发一句“只回复 OK”。看到「正在复用本次聊天密钥」和 MCP「已连接」后，就可以发下面的指令。

> 只调用一次 openai_generate_image，生成一张横版水彩雪山日出图，返回文件路径。失败就停止，不自动重试，不使用内置 ImageGen。

**密钥只填在 WorkBuddy。** App 每次启动默认开启本次复用，从经本机转发、OpenAI 已接受的普通 Responses 请求中取得密钥，仅保留在主进程内存中。关闭复用或退出即清除，切换密钥时暂停。单独测试连接不会启用生图。生图依旧需要图像模型权限和每次本机确认，会使用 API 额度。遇到 WorkBuddy 内置 ImageGen 的积分提示，请拒绝。

以后直接双击 App，保持窗口运行即可。WorkBuddy 按需启动 stdio 连接器，完成握手后才显示「已连接」。图片保存在 `%USERPROFILE%\WorkBuddy Images`。

[聊天配置与错误排查](docs/chat.md) · [生图权限、密钥复用和独立模式](docs/images.md) · [版本及 SHA-256 校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)。发布文件未做代码签名。

## 安装桌面快捷方式和命令行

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

**更新**时先退出 App、停止旧代理并断开对应连接器，再运行安装命令。既有手动解压目录不受影响。切换安装目录时，请更新连接器指向的路径。

**卸载**前先退出 App、停止代理并在 WorkBuddy 中移除连接器。需要删除生图凭据时先执行 `wbproxy remove-key`。以下命令会卸载程序、移除安装器创建且未经修改的桌面快捷方式和 PATH 项，保留图片和凭据。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1))) -Uninstall
```

独立社区项目，与腾讯和 OpenAI 无隶属关系。[架构与开发指南](docs/development.md) · [MIT 许可](LICENSE)
