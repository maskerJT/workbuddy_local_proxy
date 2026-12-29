# 构建 WorkBuddy Proxy 的 macOS 版

需要 macOS 13 或更新版本、Xcode Command Line Tools 和 Go 1.25 或更新版本。首次编译需要下载 `go.mod` 指定的依赖，已有模块缓存时可离线构建。

在源码根目录执行以下命令。脚本默认写入 `dist/macos`，可将其他输出目录作为第一个参数。已有同名产物时脚本会退出，保留原文件。

```sh
./scripts/build-macos.sh
(cd dist/macos && shasum -a 256 -c SHA256SUMS.txt)
codesign --verify --deep --strict "dist/macos/WorkBuddy Proxy.app"
```

产物包括 `WorkBuddy Proxy.app`、对应架构的 ZIP 和校验文件。Apple 芯片对应 `arm64`，Intel 对应 `x64`。可用 `GOARCH=amd64 ./scripts/build-macos.sh dist/macos-intel` 单独构建 Intel 版。

脚本使用本机临时签名，未进行 Apple 公证，也不会安装或打开应用。MCP 通过同一个可执行文件的 `-image-mcp` 参数启动。

应用的 `Contents/Resources/source.tar.gz` 包含 macOS 源码、测试、图标和构建脚本。解压到空目录后可重复以上步骤。增加源文件时需同步修改脚本中的 `inputs` 清单。Mac 和 Windows 共用 `internal/buildinfo/version.go`。脚本据此生成应用的版本号和构建号。布局和交互分别由 `dashboard_layout.go` 和 `dashboard.go` 定义，Mac 使用 AppKit 渲染。默认使用随附的 `Proxy.icns`。如需根据透明母图 `ProxyKey.png` 重新打包图标，运行 `./scripts/build-macos-icon.sh`。

## 生图密钥来源

首次使用或升级后，先在 WorkBuddy 信任并启用或重连 `openai-images`。默认通过代理对话复用，重启后先用相应服务商成功对话一次。

v0.7.3 起，可在「生图 MCP → 密钥来源」核对并同意只读访问 `~/.workbuddy-ai/models.json` 或 `~/.workbuddy/models.json`。为 OpenAI 或 Google 选择对应的模型并「保存授权」，之后无需先聊天。系统只在 `~/.wbproxy-mac/image-model-bindings` 保存授权标识，不另存密钥。选回「通过代理对话复用」并保存可撤销单家授权。「关闭复用」撤销两家授权并关闭本次对话复用。

桌面应用运行时遵循生图确认选项。按 `⌘Q` 退出后，新版连接器仍能用已授权的密钥独立生图，始终逐次确认。使用 `127.0.0.1` 地址的对话仍需保持代理运行。若要在退出后直连 Gemini，聊天地址可改为 `https://generativelanguage.googleapis.com/v1beta/openai/`，关闭 Responses API 和自定义协议，再核对授权。

## 独立更新

Mac 版的「检查并更新」只识别项目正式发布的 `macos-vX.Y.Z` 标签，排除草稿和预发行版。按版本号选取最新版本后，只接受当前架构的 ZIP。用户确认后才会下载，核对包大小、GitHub SHA-256、应用标识、版本、架构、本地签名和离线自检结果，通过后原位替换并重启。运行中的对话或生图请求会阻止替换。独立更新不修改 Windows 的安装包和 Latest 标记。

本地 v0.5.0 试用版尚未接入这个通道，需要手动升级一次。请把新版放回原位置。升级后在 WorkBuddy 重新连接 `openai-images`，以使用新版连接器。

应用为独立社区工具。钥匙图标以 WorkBuddy 的绿色猫脸为参考，金色钥匙用于区分代理和原应用。
