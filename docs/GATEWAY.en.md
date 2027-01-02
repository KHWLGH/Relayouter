[← User guide](README.en.md) · [简体中文](GATEWAY.md)

# Connect an app or script

If your chat app, editor, or script accepts a custom API URL, [enable a model](PROVIDERS.en.md#enable-models) and save the app’s original settings. For clients listed under **Agents**, [Relayouter can edit the configuration for you](USAGE.en.md#connect-a-client).

The app connects to Relayouter with a gateway key. Relayouter uses a provider key to reach the API provider. A separate gateway key for each app lets you track costs and set limits per app.

## Create a gateway key

1. Under **网关 → 网关状态** (Gateway → Status), check that the gateway is running. Click **新建密钥** and name the key after the app or device.
2. Select **普通** (Regular) and **不分组** (No group). Leave **已有密钥** blank. Click **创建密钥** and copy the generated key.
3. Under **网关密钥** (Gateway keys), select the app. Open **模型范围 → 指定**, check the models it can use, and save.

**只读** (Read only) keys can query usage, quotas, and routes. They cannot call models or MCP tools. **浏览器扩展** is reserved for the Magpie browser extension.

![Protocol URLs at the top of the gateway page and per-app usage below](screenshots/gateway-local.png)

For a quick local test, open **网关状态 → 接入示例** (Connection examples). If the panel explicitly allows `magpie` for local testing, you can temporarily use it as the API key.

## App settings

These settings use the default port and an OpenAI Chat app that appends `/chat/completions` to its Base URL.

- **Base URL** — `http://127.0.0.1:3425/v1`. If you changed the port, use the one under **网关状态**.
- **API Key** — The gateway key you just created.
- **Model ID** — Refresh the app’s list and pick a model, or copy a full ID from [the gateway’s list](#list-available-models).

Save and send a short message. Click **请求记录** beside the gateway key, or open **用量 → 请求**, select **网关** as the source, and find the request by time and provider.

### Protocol URLs

If the app adds `/v1` itself, end the Base URL at the port. For apps that require a full URL, copy the request address from **接入示例**.

| Protocol | Example Base URL | Final request path |
| --- | --- | --- |
| OpenAI Chat | `http://127.0.0.1:3425/v1` | `/v1/chat/completions` |
| OpenAI Responses | `http://127.0.0.1:3425/v1` | `/v1/responses` |
| Anthropic Messages | `http://127.0.0.1:3425` | `/v1/messages` |
| Gemini | `http://127.0.0.1:3425/v1beta` | `/v1beta/models/…:generateContent` |
| Ollama | `http://127.0.0.1:3425` | `/api/chat` or `/api/generate` |

If you can choose an authentication method, use Bearer for OpenAI, `x-api-key` for Anthropic, and `x-goog-api-key` for Gemini.

If the Gemini SDK adds `/v1beta`, stop at the port. Interactions clients use `/v1beta/interactions`. Ollama clients refresh their list at `/api/tags`. To use Ollama as a provider instead, see [Connect a local model](PROVIDERS.en.md#connect-a-local-model).

## Manage the gateway model list

In **网关 → 模型列表**, search by name, model ID, provider, or agent. A member model or its provider also matches the routing groups it belongs to. Click a section heading to collapse or expand it. Hover over a model name to see its capabilities.

Copy one full ID from its row, or use the toolbar’s copy button to copy all matching IDs, including matches in collapsed sections. Each distinct ID appears on its own line. To check which models an app can use, [query the list with its key](#list-available-models).

When several model types are available, filter them under **全部类型** (All types). Image, video, embedding, reranking, speech, and decision models are grouped by endpoint. Use the copy button beside a heading to copy the request path, such as `/v1/embeddings`. Manage these listings under **非聊天模型** (Non-chat models) on the provider.

The switch beside a chat model controls its visibility across agents. Under **批量** (Batch), hide matching models, hide only matching group members, or restore matches. Models in use stay visible. Click a routing group’s name to edit it.

![Gateway list grouped by provider, showing full IDs, clients using each model, and global visibility switches](screenshots/gateway-models.png)

Provider settings and [each client’s model list](ROUTING.en.md#customize-the-model-list) still apply after you restore a model. A hidden model remains callable by ID. To prevent calls, [restrict access](#restrict-access).

## Check the connection

### List available models

Run this in a new PowerShell window. Enter the full URL from **网关状态 → 模型列表**, then the app’s gateway key. PowerShell hides the key as you type. The script stores it in an environment variable for the examples below. Close the window after testing.

```powershell
$modelsUri = Read-Host 'Model list URL'
$secret = Read-Host 'Gateway key' -AsSecureString
$env:MAGPIE_GATEWAY_KEY = [System.Net.NetworkCredential]::new('', $secret).Password
$headers = @{ Authorization = "Bearer $env:MAGPIE_GATEWAY_KEY" }
(Invoke-RestMethod -Uri $modelsUri -Headers $headers -Method Get).data.id
```

Each line is a model ID available to this key. Keep any provider or routing group prefix. If you see an alias such as `daily-chat`, use it as shown. For an empty list, check that the provider and model are on, then review [key permissions](#restrict-access).

### Query by model type

New regular keys list chat models by default. Run the command again with a `?kind=` suffix from the table. Omit this parameter when calling a model.

| Type | URL suffix |
| --- | --- |
| Image or video generation | `/v1/models?kind=image,video` |
| Embeddings or reranking | `/v1/models?kind=embedding,rerank` |
| Speech synthesis or transcription | `/v1/models?kind=speech,transcription` |
| System One decision models | `/v1/models?kind=decision` |
| All types visible to this key | `/v1/models?kind=all` |

For apps that only read the default list, select the regular key under **网关 → 网关密钥** and turn on **同时列出图像、视频等模型**. Refresh to include image, video, embedding, and reranking models.

### Test a request

Under **网关状态 → 接入示例**, choose the protocol your app uses and a model you just listed. Click **复制示例** and run it in the same PowerShell window. Requests consume quota.

For Ollama, send a message in the app. For classification and similar tasks, choose a decision model or group. The System One example under **接入示例** uses `/v1/systemone`. Apps that use OpenAI Decisions call `/v1/decisions`.

| Result | What to check |
| --- | --- |
| Connection failed | Check the gateway and port. Other devices need the [LAN address](#ports-and-lan-access). |
| HTTP 401 | Check the gateway key and authentication method. |
| HTTP 403 | Check the key type, model and account scopes, and provider permissions. |
| Example works, app gets 404 | Look for duplicate `/v1` or `/v1beta` in the final path. |
| HTTP 429 | [Check the route](ROUTING.en.md#rate-limits) to see who rejected the request. |

## Restrict access

Select an app under **网关 → 网关密钥** and click **添加限额**. Choose a reset period and enter a USD or token cap. A value of `0` leaves that field unlimited. A blank **模型范围** in this form counts all models toward the cap. Use the permissions below to control which models the app can call.

![Monthly usage, limits, and access controls for a gateway key](screenshots/keys.png)

- **模型范围** (Model scope) accepts models, routing groups, or all models from a provider. Choose **禁用模型** for apps that only call MCP tools.
- **账号范围** (Account scope) includes or excludes provider keys, subscriptions, and account groups. Selecting accounts opens all models from their provider by default. Narrow the model scope as needed. Exclusions always apply.
- **MCP 工具** grants access to individual tools or an entire server. Choose **禁用 MCP** to disable all tools.
- **密钥组** (Key groups) share caps, permissions, aliases, and request settings. Each key tracks usage separately. A key adopts group settings on joining and keeps them on leaving.

In **手动** mode, enter one rule per line. Prefix model regular expressions with `re:`. **默认** clears that scope restriction. List models again after editing. If a service is still missing, check **供应商 → 路由与权限 → 网关密钥授权**.

## Keep a stable model name

Under **网关密钥 → 模型别名**, click **添加别名** and select an authorized model or [routing group](ROUTING.en.md#create-a-routing-group). Enter `daily-chat` under **应用使用的名称** and save.

Refresh the app’s list and choose `daily-chat`. To switch later, change only **目标模型** (Target model). Model and account permissions still apply. Editing a group alias affects every app in the group.

## Ports and LAN access

After changing the port under **网关状态**, follow the prompt to update connected clients. Update the Base URL yourself in manually configured apps. If set, `MAGPIE_ADDR` supplies the listening address.

Start the built-in gateway in this window and open **局域网共享** (LAN sharing). Review **允许来源** (Allowed sources) and **远程连接** (Remote connections) before clicking **开启共享**. **The gateway listens on all network interfaces, including public ones.**

Other devices connect with the LAN address from **接入示例** and an enabled gateway key. Mutual TLS also requires a client certificate.

To disconnect, restore the app’s previous URL, key, and model, then disable its gateway key. **轮换密钥** immediately invalidates the old value and any temporary keys it issued.
