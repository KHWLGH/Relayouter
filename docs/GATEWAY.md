[← 使用手册](README.md) · [English](GATEWAY.en.md)

# 手动接入应用

聊天应用、编辑器和脚本可以通过自定义 API 地址连接 Relayouter。配置前，先[启用模型](PROVIDERS.md#启用模型)并保存应用的原设置。「Agents」中列出的客户端可由 [Relayouter 自动配置](USAGE.md#接入客户端)。

应用使用**网关密钥**访问 Relayouter，Relayouter 使用**上游密钥**访问 API 供应商。给聊天应用和编辑器分别创建网关密钥，即使共用同一个上游账号，也可以分开统计费用。

## 创建网关密钥

1. 在「网关 → 网关状态」确认网关正在运行。点「新建密钥」，用应用或设备的名字命名。
2. 选择「普通」和「不分组」，「已有密钥」留空。点「创建密钥」，复制生成的密钥。
3. 打开「网关密钥」，选中刚才的应用，在「模型范围 → 指定」勾选允许它使用的模型并保存。

![网关状态页，上方可复制各协议的地址，下方按应用显示请求和费用](screenshots/gateway-local.png)

本机测试可使用「网关状态 → 接入示例」中的配置。仅当面板提示允许使用 `magpie` 测试时，才可将它临时填入 API Key。

## 填写应用设置

以下以使用默认端口的 OpenAI Chat 应用为例。应用会自动在 Base URL 后追加 `/chat/completions`。

- **Base URL** 填 `http://127.0.0.1:3425/v1`。改过端口时，以「网关状态」为准。
- **API Key** 填刚才创建的网关密钥。
- **模型 ID** 从应用刷新的列表中选择。需要手填时，复制[模型列表](#列出可用模型)中的完整 ID。

保存后发送一条短消息。在这把网关密钥旁点击「请求记录」，或在「用量 → 请求」中将来源设为「网关」，按时间和供应商查找。

### 不同接口的地址

应用自动补全 `/v1` 时，Base URL 只填到端口。需要完整 URL 时，直接复制「接入示例」中的请求地址。

| 应用使用的接口 | Base URL 示例 | 最终请求路径 |
| --- | --- | --- |
| OpenAI Chat | `http://127.0.0.1:3425/v1` | `/v1/chat/completions` |
| OpenAI Responses | `http://127.0.0.1:3425/v1` | `/v1/responses` |
| Anthropic Messages | `http://127.0.0.1:3425` | `/v1/messages` |
| Gemini | `http://127.0.0.1:3425/v1beta` | `/v1beta/models/…:generateContent` |
| Ollama | `http://127.0.0.1:3425` | `/api/chat` 或 `/api/generate` |

如果应用允许选择认证方式，OpenAI 用 Bearer，Anthropic 用 `x-api-key`，Gemini 用 `x-goog-api-key`。

Gemini SDK 如果自带 `/v1beta`，只填到端口。使用 Interactions 的客户端请求 `/v1beta/interactions`。Ollama 客户端刷新模型列表时会访问 `/api/tags`。要把 Ollama 作为供应商加入 Relayouter，见[连接本地模型](PROVIDERS.md#连接本地模型)。

## 检查接入

### 列出可用模型

在 PowerShell 中运行以下命令。按提示依次输入「网关状态 → 模型列表」的完整地址和应用使用的网关密钥。输入密钥时，PowerShell 会隐藏密钥内容。

```powershell
$modelsUri = Read-Host '模型列表地址'
$secret = Read-Host '网关密钥' -AsSecureString
$env:MAGPIE_GATEWAY_KEY = [System.Net.NetworkCredential]::new('', $secret).Password
$headers = @{ Authorization = "Bearer $env:MAGPIE_GATEWAY_KEY" }
(Invoke-RestMethod -Uri $modelsUri -Headers $headers -Method Get).data.id
```

每行是当前密钥可用的一个模型 ID。使用时保留供应商或路由组前缀，别名（如 `daily-chat`）按原样填写。列表为空时，检查供应商和模型是否已启用，再检查[密钥权限](#限制访问范围)。

### 按类型查询模型

新建的普通网关密钥默认只列出对话模型。查询其他类型时，在模型列表地址末尾添加 `?kind=` 参数，再运行上面的命令。例如，`/v1/models?kind=embedding` 只列出向量模型。调用模型时无需此参数。

| 要查询的模型 | 模型列表地址末尾 |
| --- | --- |
| 图像或视频生成 | `/v1/models?kind=image,video` |
| 向量化或重排序 | `/v1/models?kind=embedding,rerank` |
| 语音合成或转写 | `/v1/models?kind=speech,transcription` |
| System One 决策模型 | `/v1/models?kind=decision` |
| 这把密钥可见的全部类型 | `/v1/models?kind=all` |

如果应用只读取默认列表，在「网关 → 网关密钥」选中它的普通密钥，打开「同时列出图像、视频等模型」。刷新后，列表里会增加图像、视频、向量和重排序模型。

### 测试实际请求

在「网关状态 → 接入示例」选 OpenAI Chat、OpenAI Responses、Anthropic Messages 或 Gemini，再选刚才查到的模型，点「复制示例」。在同一个 PowerShell 窗口运行，示例会读取上一步设置的 `MAGPIE_GATEWAY_KEY`。对话请求会消耗账号额度。

Ollama 客户端可以直接发消息测试。System One 用于分类等决策任务，调用 `/v1/systemone`，需要选择决策模型或决策组。

| 测试结果 | 下一步 |
| --- | --- |
| 连接失败 | 查看网关是否已启动，应用里的端口是否正确。其他设备需要使用[局域网地址](#端口与局域网)。 |
| HTTP 401 | 确认使用的是当前有效的网关密钥，检查认证方式。 |
| HTTP 403 | 检查密钥类型、模型范围、账号范围及供应商的「网关密钥授权」。 |
| 示例成功，应用报 404 | 检查应用最终拼出的路径，尤其是重复的 `/v1` 或 `/v1beta`。 |
| HTTP 429 | 在[请求路由](ROUTING.md#处理限流)区分上游限流和网关拒绝。 |

## 限制访问范围

在「网关 → 网关密钥」选中应用，点「添加限额」设置消费上限。进度条会显示本周期已经用了多少。

![一把普通网关密钥的本月用量、限额进度与访问权限入口](screenshots/keys.png)

- **模型范围** 可以选模型、路由组，或某家供应商的全部模型。应用只调用 MCP 工具时，可以选「禁用模型」。
- **账号范围** 可以指定或排除密钥、订阅账号和账号组。指定账号后，还能进一步限制它可用的模型。
- **密钥组** 让多把密钥共用限额设置、访问范围、别名和请求设置。各自的用量分开计算。

选择「手动」可以逐行填写 ID、通配符和模型正则表达式。「默认」会清除这一项的范围限制。修改后再查一次模型列表。如果仍然缺少某个服务，检查「供应商 → 路由与权限 → 网关密钥授权」。

## 让应用一直使用同一个模型名

在「网关密钥 → 模型别名」点击「添加别名」，选择已授权的模型或[路由组](ROUTING.md#创建路由组)，在「应用使用的名称」中填写 `daily-chat` 并保存。

应用刷新列表后就能选 `daily-chat`。以后换模型只需修改「目标模型」，原来的模型和账号权限仍然有效。如果别名属于密钥组，同组的应用都会跟着切换。

## 端口与局域网

在「网关状态」修改端口后，按提示更新已接入的客户端。手动连接的应用需要修改 Base URL。设置了 `MAGPIE_ADDR` 时，网关使用环境变量指定的监听地址。

**从其他设备连接**时，在运行 Relayouter 的电脑上检查「允许来源」和「远程连接」，再打开「局域网共享」。这会让网关监听所有网络接口。给设备单独建一把网关密钥，从「接入示例」复制局域网地址。启用双向 TLS 时，设备还需要提供客户端证书。

要停用连接，先在应用里恢复原来的地址、密钥和模型，再关闭对应的网关密钥。使用「轮换密钥」后，旧值会立即失效。
