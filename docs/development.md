# 开发和发布

Windows 桌面版与命令行版共用 Go 源码。构建需要 Go 1.25 或更新版本，依赖 `github.com/Microsoft/go-winio` 和 `golang.org/x/sys`，版本由 `go.mod` 和 `go.sum` 固定。用户运行发布包无需安装 Go 或额外运行时。macOS 支持原生桌面应用，Linux 可使用命令行聊天代理。

| 位置 | 职责 |
| --- | --- |
| 项目根目录、`internal/appicon` | 桌面窗口、图标、命令行解析、本机服务生命周期、尝试打开 WorkBuddy |
| `internal/chat` | 检查请求、转发、修正 JSON 和 SSE，提供统计与可选状态页 |
| `internal/connector` | 识别 `.workbuddy` 和 `.workbuddy-ai`，在选定的用户目录中经确认补充缺失的 `openai-images` |
| `internal/bridge` | Windows 命名管道和 macOS 本机套接字，核对两端进程用户和程序路径，传递生图请求与结果 |
| `internal/images` | MCP stdio、握手状态、会话密钥、模型授权、独立凭据、生图确认及 PNG 保存 |
| `internal/update` | 检查 GitHub 正式版、下载完整性校验、Windows 原位替换与重启 |
| `internal/upstream`、`internal/buildinfo` | 官方上游地址、网络策略、脱敏错误类别及版本号 |

## 共用桌面界面

`dashboard_layout.go` 定义两端的布局、控件位置和按钮文案，`dashboard.go` 处理状态、复制、模型选择和付费生图确认。Windows 用 Win32 渲染，Mac 用 AppKit 渲染。改动交互时同步维护 `dashboard_test.go` 和 Windows 的 `scripts/test-desktop.ps1`。新增操作时核对 `controls_darwin.h` 的编号。

Windows 关闭窗口时仅在托盘图标可用时隐藏，用户可单击图标或重新启动 EXE 恢复。托盘右键退出或主窗口 `Ctrl+Q` 会结束进程。Mac 通过菜单栏或 Dock 恢复，按 `⌘Q` 退出。

## 进程和密钥边界

`WorkBuddy Proxy.exe` 无参数启动时打开桌面窗口，监听 `127.0.0.1:8765` 和本机命名管道。WorkBuddy 另行以 `-image-mcp` 启动 stdio 子进程。子进程仅向标准输出写 JSON-RPC 消息，收到 `initialize` 和有效的 `notifications/initialized` 后持有 Windows 命名事件，直到会话退出。事件按安装目录及代理端口隔离，只表示握手状态，不参与授权。Windows 桌面版会区分已结束的短会话与仍在运行的会话。已接入后点击「检查配置」，以当前 EXE 执行离线握手和 `tools/list`，不运行配置文件中的命令，不触发真实会话信号。

- 未指定模型来源的服务商默认通过代理对话复用。OpenAI 普通 `POST /v1/responses` 在同一次启用期间收到上游 HTTP 200 的 JSON 或 SSE 响应头后，才暂存符合条件的密钥。跳过连接测试、错误响应及带有 `OpenAI-Organization` 或 `OpenAI-Project` 的请求。关闭复用、退出或遇到不同的有效密钥会清空会话密钥，换密钥时暂停复用。命令行聊天入口不启用此功能。
- 默认连接器经本机通道传递提示词、画幅和服务商标记，由桌面主进程确认并提交生图请求。管道不传密钥，聊天 HTTP 端口不提供生图路由。v0.7.3 起，桌面应用未运行时，已授权的 stdio 连接器可独立调用生图接口，每次请求都需本机确认。明确指定 `-proxy-port` 时仍使用 Windows 的独立 OpenAI 凭据。
- 用户选择独立模式时，可通过 `wbproxy images` 将生图凭据保存到 Windows 凭据管理器。桌面入口按用户选择处理生图确认，独立 CLI 默认仍逐次确认。仅「始终免确认」将 DWORD 值 `1` 写入 `HKCU\Software\WorkBuddyLocalProxy\SkipOpenAIAndGeminiConfirmation`，其他两种模式均清除此值。读取失败时恢复逐次确认。详见[生图说明](images.md)。

### 模型授权

- 默认不读取 WorkBuddy 的 `models.json`。用户在「密钥来源」同意后，只读选定标准目录下的模型文件。仅允许官方或本项目本地地址和对应服务商的兼容模型。选择对每家服务商独立生效。生图请求只发往固定的官方接口。
- 仅保存授权标识，Mac 使用 `~/.wbproxy-mac/image-model-bindings`，Windows 使用 `HKCU\Software\WorkBuddyLocalProxy` 下的 `ImageModelBindings` 二进制值。密钥不会额外落盘、进入 MCP 配置或返回给调用方。模型条目 ID、名称、地址和密钥共同参与指纹计算。同名候选隐藏，指纹不匹配时需重新选择，不自动更换付费账户。
- 「关闭复用」清除两家授权和本次对话复用。仅退出桌面应用会保留授权。独立运行的 stdio 不沿用桌面免确认偏好。测试用临时用户目录和合成模型配置，检查撤销、更换密钥、服务商隔离，以及离线握手不会访问模型服务。

### Google 路由与密钥

- Gemini 仅转发模型列表和对话，使用 [Google Chat Completions 兼容接口](https://aistudio.google.com/docs/openai)。拒绝非 Gemini 模型、误填的服务商密钥和重定向，错误消息不回显 Google 响应体。使用对话复用时，首次返回有效对话选项后才复用 Google 密钥。两家的内存状态互相独立，切换账号时只暂停对应服务。
- 为兼容丢弃 [工具调用签名](https://aistudio.google.com/docs/thought-signatures) 的客户端，最多在内存缓存 128 条 Google 返回的签名，按密钥摘要、模型、调用 ID 和函数名匹配，15 分钟后不再使用。不会伪造签名。
- `gemini_generate_image` 调用固定的 Google `gemini-nano-banana-3:generateContent`。单次请求一张 1K 图片，Google 密钥通过请求头传递。保留 OpenAI 原有双字段本机协议，Google 使用额外标记，旧主程序拒绝此格式。首次升级时旧版单服务商免确认不自动扩展到 Google。
- 桌面网络检测会分别查询两家的认证入口，不发送密钥，不改变对话计数。

## 模型选择

桌面版默认跟随 WorkBuddy。两端的下拉框在未勾选时只选择待复制的模型。勾选「固定使用」或在固定期间切换模型需要确认。拒绝会恢复原选项与勾选状态，取消勾选则解除固定并保留下拉选择。该设置仅保存在本进程，HTTP 接口不提供写入操作。普通请求按开始处理时的选择转发。旧式测试连接仍验证所填写的模型，Sol 和 Astra 使用低推理强度。

固定模式在 96 MiB 的单请求限制内读取 Responses 和 compact 请求体，只替换顶层 `model` 值为 `gpt-6.2-sol` 或 `gpt-6.3-astra` 的请求。其他模型、工具定义、历史对话和嵌套字段保留。遇到重复模型字段或无效 JSON 时在本机拒绝。测试位于 `internal/chat/model_test.go`。

## Windows 桌面版更新

1. 仅点击「检查并更新」时，通过独立的 HTTPS 请求访问本项目的 GitHub Releases 最新正式版 API。请求不带模型密钥、提示词或用户配置。只接受更高的 `v主版本.次版本.修订号`，按当前程序架构选择对应的单文件 EXE。
2. 用户确认后才从固定仓库和标签下载。重定向限 GitHub 发布资源域名。下载上限 64 MiB，校验长度与 GitHub 发布元数据中的 SHA-256。临时文件在执行前核对摘要，执行 `-version` 和 `-check` 离线检查。发布源和摘要来自同一个 GitHub 仓库，校验无法替代发布者签名。
3. 若有对话或生图正在处理，本次更新停止。原程序先改名备份，新程序就位后重新核对摘要，再从原路径启动。替换或进程创建失败时尝试恢复备份。新版等旧进程退出后再接管本机端口。旧连接器仍占用原程序时可能留下 `.previous` 文件。
4. 只更新桌面程序。PowerShell 安装用户如需同步更新命令行工具，请按 README 重新运行安装命令。

## 本地验证

在仓库根目录验证控制台版。测试使用模拟数据和本地服务，离线自检不读取凭据或调用付费模型。

```sh
go vet ./...
go test ./...
go build -trimpath -buildvcs=false -o workbuddy-local-proxy.exe .
./workbuddy-local-proxy.exe check
```

在 Windows PowerShell 中编译桌面版。请保留文件名，命名管道会校验可执行文件路径。

```powershell
go build -trimpath -buildvcs=false -ldflags '-H=windowsgui -X main.desktopBuild=1' -o 'WorkBuddy Proxy.exe' .
```

macOS 或 Linux 可再运行 `go test -race ./...`。Windows 上请分别核验桌面入口、原命令行参数、HTTP 状态页、MCP 握手与断开，以及关闭复用后的状态。提交问题时请提供版本、复现步骤和脱敏状态码，勿附 API Key、真实会话或完整配置文件。

Windows 和 Mac 共用透明母图 `packaging/macos/ProxyKey.png`。运行 `go generate ./internal/appicon` 重新生成 Windows x64 和 ARM64 的多尺寸图标与应用清单资源，提交时带上两份 `.syso`。运行 `go test ./internal/appicon` 核对图标组、尺寸和清单。

## 发布 Mac 包

1. 两端共用 `internal/buildinfo/version.go` 的版本号，Mac 构建脚本据此写入版本和构建号。运行测试，按[构建说明](../packaging/macos/README.md)打包 Apple 芯片和 Intel 两个版本，合并各自的 SHA256SUMS.txt。
2. 使用独立的 `macos-vX.Y.Z` 标签，指向包含 Mac 代码的已测试提交。先创建草稿，上传两个 macOS ZIP 和校验文件。发布时显式选择 `--latest=false`，保留 Windows 的 Latest 和 PowerShell 安装固定版本。
3. 比对发布前后的 Windows Latest 标签、文件名和 SHA-256，确认没有改变。验证两个 Mac ZIP 与校验文件匹配，并用「检查并更新」核对 Mac 通道。

Mac 版只读取本仓库的 GitHub Releases 列表，忽略草稿、预发布和非 Mac 标签，按语义版本号选择最新版。每次检查最多读取 10 页，每页 30 条，无法完整读取时停止。下载仅接受对应架构的文件名、版本、固定来源和 SHA-256。Windows 保留 `/releases/latest` 与 `vX.Y.Z` 标签。

## 发布 Windows 包

1. 核对共享版本号 `internal/buildinfo/version.go`。在 macOS 或 Linux 上准备 Go、zip 和 shasum 或 sha256sum。
2. 运行 `sh scripts/release.sh` 生成两个架构的单文件 GUI、ZIP 和 SHA256SUMS.txt。准备发布时运行 `sh scripts/release.sh --pin-installer`，同步更新 PowerShell 安装器中的版本和校验值。校验值对应本次产物，请原样上传。两个 ZIP 均包含桌面版和原控制台版。
3. 在发布分支运行 CI，核对上传的 ZIP 摘要。安装脚本使用固定标签，须确保对应下载链接已可用。可先发布预发行版，并从对应分支手动运行 Windows installer 工作流。
4. 确认安装、旧版升级、MCP 发现和卸载测试通过后，再更新 main 分支与最新版。保持 `workbuddy-local-proxy.exe` 路径和 `-image-mcp` 参数，以兼容现有连接器。

## 聊天代理的原理和边界

```text
WorkBuddy → 127.0.0.1:8765/v1        → https://api.openai.com/v1
          → 127.0.0.1:8765/gemini/v1 → https://generativelanguage.googleapis.com/v1beta/openai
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

- OpenAI 路由仅允许 `POST /v1/responses`、`POST /v1/responses/compact` 和 `GET /v1/models`，固定发往 OpenAI 官方 HTTPS 地址。除固定连接测试外，不转换普通 Chat Completions 对话。不支持任意目标、重定向或 WebSocket。
- 请求体上限 96 MiB，单个 JSON 响应或单个 SSE 事件上限 64 MiB。最多 8 个并发请求，等待上游响应头最长 5 分钟，单次上游请求最长 30 分钟。超限或中断可能导致任务失败。
- 本机 HTTP 段使用回环地址。聊天代理在内存中接收并转发密钥和对话，不落盘、不写访问日志、不主动收集遥测。WorkBuddy 自己的密钥存储及日志策略仍然适用。请只在可信电脑上运行，并确认端口属于本程序。勿将端口共享至局域网或公网。
- 开发依据为 WorkBuddy AI 5.12.4 的 macOS 错误样本及模拟数据。自动化测试不使用真实密钥。Windows 客户端版本、模型权限和实际任务仍需在目标机验证。[GPT-6.2 Sol 模型说明](https://developers.openai.com/api/docs/models/gpt-6.2-sol)
