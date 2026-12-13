# WorkBuddy Local Proxy

[![CI](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/ci.yml)
[![Windows installer](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml/badge.svg)](https://github.com/maskerJT/workbuddy_local_proxy/actions/workflows/installer.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-informational)](LICENSE)

在 Windows 版 WorkBuddy 中使用自己的 OpenAI API。聊天代理和生图连接器可独立使用。无需管理员权限、Python 或 Node.js。

| 你想做什么 | 安装后运行 |
| --- | --- |
| 修复部分 Responses 对话在结束时出现的 10000 错误 | [`wbproxy start`](docs/chat.md) |
| 用自己的 API Key 生成 PNG | [`wbproxy images`](docs/images.md) |
| 离线检查聊天和生图功能 | `wbproxy check` |

**已经用 TUN 跑通聊天？** 保留当前设置，直接配置生图。已有 v0.2.0 命令行用户可以原地升级，旧连接器路径仍然有效。

## 命令行安装（推荐）

在 Windows PowerShell 5.1 或 PowerShell 7 中运行下面一行。它会下载并执行[本项目的安装脚本](install.ps1)，请先确认信任该来源。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1)))
```

脚本会选择 x64 或 ARM64，检查发布包的 SHA-256，并运行离线自检。安装到 `%LOCALAPPDATA%\Programs\WorkBuddyLocalProxy\bin`，仅更新当前用户的 PATH。不会自动启动代理、读取密钥或修改 WorkBuddy 配置。

也可以直接下载 [Windows x64（Intel / AMD）](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-amd64.zip) 或 [Windows ARM64（骁龙等）](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest/download/workbuddy-local-proxy-windows-arm64.zip)。发行包未做代码签名，可核对[校验值](https://github.com/maskerJT/workbuddy_local_proxy/releases/latest)。完整解压后按 `START-HERE.txt` 操作。

## 启用聊天

1. 运行 `wbproxy start`，保留终端窗口。ZIP 用户可双击 `workbuddy-local-proxy.exe`。
2. 在 WorkBuddy 的自定义模型中填写地址 `http://127.0.0.1:8765/v1`、模型名 `gpt-6.2-sol` 和自己的 OpenAI API Key。开启 **OpenAI Responses API**，关闭自定义协议。
3. 保存后新建对话，手动选中模型，发送“只回复 OK”。查看[本机状态页](http://127.0.0.1:8765/)的转发次数和错误提示。

仅支持特定的连接测试和 Responses 请求。真实对话及 WorkBuddy 的连接测试会使用 API 额度。[聊天配置和 400、502、10000 排查](docs/chat.md)

## 启用生图

1. 运行 `wbproxy images`。ZIP 用户双击 `Setup-Images.cmd`。只在本机向导里输入生图密钥，按回车。密钥保存在当前用户的 Windows 凭据管理器。
2. 确认已复制**不含密钥的 JSON**，在 WorkBuddy → 连接器 → 自定义连接器中粘贴、保存并启用。需要支持本地 stdio MCP 的桌面版本。
3. 新建本地对话，选择支持工具调用的模型，发送下面的指令。

> 只调用一次 openai_generate_image，生成一张横版水彩日出图并返回文件路径。失败就停止，不自动重试，不使用内置 ImageGen。

本机确认后向 OpenAI 提交一次生图请求，使用 API 额度。若 WorkBuddy 另行提示内置工具扣积分，请拒绝。图片保存在 `%USERPROFILE%\WorkBuddy Images`。[生图权限、计费和排错](docs/images.md)

## 常用操作

| 操作 | 命令 |
| --- | --- |
| 查看帮助或版本 | `wbproxy help`、`wbproxy version` |
| 通过可信的本机 HTTP 代理启动聊天 | `wbproxy proxy` |
| 自选端口且不打开浏览器 | `wbproxy start --port 18765 --no-browser`，同步修改 WorkBuddy 地址 |
| 查看状态页 | `wbproxy status`，自选端口时加 `--port 18765` |
| 再次显示连接器配置 | `wbproxy image-config` |
| 删除生图凭据 | `wbproxy remove-key`，输入 Y 确认 |

**更新**时先停止通过命令行安装的服务并断开对应连接器，再运行安装命令。既有手动解压目录不受影响。切换安装目录时，请更新连接器指向的路径。

**卸载**前先停止代理并在 WorkBuddy 中移除连接器。需要删除生图凭据时先执行 `wbproxy remove-key`。以下命令会卸载程序并去掉安装器添加的 PATH 项，保留图片和凭据。

```powershell
& ([scriptblock]::Create((Invoke-RestMethod https://raw.githubusercontent.com/maskerJT/workbuddy_local_proxy/main/install.ps1))) -Uninstall
```

独立社区项目，与腾讯和 OpenAI 无隶属关系。[架构与开发指南](docs/development.md) · [MIT 许可](LICENSE)
