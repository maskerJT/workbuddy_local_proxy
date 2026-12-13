# 开发和发布

运行时只使用 Go 标准库。聊天可运行于 Windows、macOS 和 Linux。生图向导使用 Windows 凭据管理器和本机确认窗口。

| 目录 | 职责 |
| --- | --- |
| 项目根目录 | 解析新旧命令，选择运行方式，管理本地 HTTP 服务的启动与退出 |
| `internal/chat` | 处理本机路由，检查模型请求，转发并修正 JSON 和 SSE，提供本机状态页 |
| `internal/images` | 实现 MCP 标准输入输出、生图确认、凭据管理和 PNG 保存 |
| `internal/upstream` | 定义 OpenAI 地址、直连和 HTTP 代理行为、安全的错误类别 |
| `internal/buildinfo` | 统一程序、状态页、MCP 和用户代理标头的版本号 |

两个模式各自建立网络连接。聊天密钥来自 WorkBuddy 请求，生图密钥来自当前 Windows 用户的独立凭据。生图不占用 8765，不经过聊天服务。MCP 进程只在标准输出写 JSON-RPC 消息。

## 本地验证

在 Go 1.25 或更新版本中运行以下命令。测试使用模拟数据和回环服务，离线自检仅在内存中处理模拟输入。

```sh
go vet ./...
go test ./...
go build -trimpath -buildvcs=false -o workbuddy-local-proxy.exe .
./workbuddy-local-proxy.exe check
```

macOS 或 Linux 可再运行 `go test -race ./...`。Windows CI 还会启动 EXE，分别验证命令行、原始启动参数、HTTP 状态页和 MCP 工具发现。提交问题时请提供版本、复现步骤和脱敏状态码，不要提供 API Key、真实会话或完整配置文件。

## 发布 Windows 包

1. 更新 `internal/buildinfo/version.go`。使用 macOS 或 Linux 的 Go、zip 和 shasum 或 sha256sum。
2. 运行 `sh scripts/release.sh` 仅生成两个架构的 ZIP 和 SHA256SUMS.txt。准备发布时运行 `sh scripts/release.sh --pin-installer`，同步更新 PowerShell 安装器中的版本和校验值。校验值对应本次产物，请原样上传。
3. 在发布分支运行 CI，核对上传的 ZIP 摘要。安装脚本使用固定标签，须确保对应下载链接已可用。可先发布预发行版，并从对应分支手动运行 Windows installer 工作流。
4. 确认安装、旧版升级、MCP 发现和卸载测试通过后，再更新 main 分支与最新版。保持 `workbuddy-local-proxy.exe` 路径和 `-image-mcp` 参数，以兼容现有连接器。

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
