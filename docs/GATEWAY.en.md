[← User guide](README.en.md) · [简体中文](GATEWAY.md)

# Connect an app or script

If your chat app, editor, or script accepts a custom API URL, [enable a model](PROVIDERS.en.md#enable-models) and save the app’s original settings. For clients listed under **Agents**, [Relayouter can edit the configuration for you](USAGE.en.md#connect-a-client).

Your app uses a **gateway key** to reach Relayouter. Relayouter uses a **provider key** to reach the API provider. Separate gateway keys let you track spending for a chat app and an editor individually, even when both use the same provider account.

## Create a gateway key

1. Under **网关 → 网关状态** (Gateway → Status), check that the gateway is running. Click **新建密钥** and name the key after the app or device.
2. Select **普通** (Regular) and **不分组** (No group). Leave **已有密钥** blank. Click **创建密钥** and copy the generated key.
3. Open **网关密钥** (Gateway keys) and select the app. Under **模型范围 → 指定**, check the models it can use and save.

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

## Check the connection

### List available models

Run this in PowerShell. Enter the full URL from **网关状态 → 模型列表** at the first prompt and the app’s gateway key at the second. PowerShell hides the key as you type.

```powershell
$modelsUri = Read-Host 'Model list URL'
$secret = Read-Host 'Gateway key' -AsSecureString
$env:MAGPIE_GATEWAY_KEY = [System.Net.NetworkCredential]::new('', $secret).Password
$headers = @{ Authorization = "Bearer $env:MAGPIE_GATEWAY_KEY" }
(Invoke-RestMethod -Uri $modelsUri -Headers $headers -Method Get).data.id
```

Each line is a model ID available to this key. Keep any provider or routing group prefix. If you see an alias such as `daily-chat`, use it as shown. For an empty list, check that the provider and model are on, then review [key permissions](#restrict-access).

### Query by model type

New regular keys list chat models by default. To query other types, add `?kind=` to the model list URL and rerun the command. For example, `/v1/models?kind=embedding` lists only embedding models. Omit this parameter when calling a model.

| Type | URL suffix |
| --- | --- |
| Image or video generation | `/v1/models?kind=image,video` |
| Embeddings or reranking | `/v1/models?kind=embedding,rerank` |
| Speech synthesis or transcription | `/v1/models?kind=speech,transcription` |
| System One decision models | `/v1/models?kind=decision` |
| All types visible to this key | `/v1/models?kind=all` |

For apps that only read the default list, select the regular key under **网关 → 网关密钥** and turn on **同时列出图像、视频等模型**. Refresh to include image, video, embedding, and reranking models.

### Test a request

Under **网关状态 → 接入示例**, choose OpenAI Chat, OpenAI Responses, Anthropic Messages, or Gemini. Select a model from the list and click **复制示例**. Run it in the same PowerShell window so the example can read `MAGPIE_GATEWAY_KEY` from the previous step. Chat requests consume quota.

For Ollama, send a message in the app. System One uses `/v1/systemone` for tasks such as classification and requires a decision model or group.

| Result | What to check |
| --- | --- |
| Connection failed | Check the gateway and port. Other devices need the [LAN address](#ports-and-lan-access). |
| HTTP 401 | Check the gateway key and authentication method. |
| HTTP 403 | Check the key type, model and account scopes, and provider permissions. |
| Example works, app gets 404 | Look for duplicate `/v1` or `/v1beta` in the final path. |
| HTTP 429 | [Check the route](ROUTING.en.md#rate-limits) to see who rejected the request. |

## Restrict access

Select an app under **网关 → 网关密钥** and click **添加限额** to set a spending cap. The progress bar shows usage for the current period.

![Monthly usage, limits, and access controls for a gateway key](screenshots/keys.png)

- **模型范围** (Model scope) accepts models, routing groups, or all models from a provider. Choose **禁用模型** for apps that only call MCP tools.
- **账号范围** (Account scope) includes or excludes provider keys, subscriptions, and account groups. You can further limit the models for a selected account.
- **密钥组** (Key groups) share limit settings, scopes, aliases, and request settings. Each key tracks its own usage.

Use **手动** to enter IDs, wildcards, or model regular expressions on separate lines. **默认** clears that scope restriction. List models again after editing. If a service is still missing, check **供应商 → 路由与权限 → 网关密钥授权**.

## Keep a stable model name

Under **网关密钥 → 模型别名**, click **添加别名** and select an authorized model or [routing group](ROUTING.en.md#create-a-routing-group). Enter `daily-chat` under **应用使用的名称** and save.

Refresh the app’s list and choose `daily-chat`. To switch later, change only **目标模型** (Target model). Model and account permissions still apply. Editing a group alias affects every app in the group.

## Ports and LAN access

After changing the port under **网关状态**, follow the prompt to update connected clients. Update the Base URL yourself in manually configured apps. If set, `MAGPIE_ADDR` supplies the listening address.

**To connect another device**, review **允许来源** (Allowed origins) and **远程连接** (Remote connections) before enabling **局域网共享** on the host. This listens on all network interfaces. Create a key for the device and copy the LAN address from **接入示例**. Mutual TLS also requires a client certificate.

To disconnect, restore the app’s previous URL, key, and model, then disable its gateway key. Rotating a key with **轮换密钥** invalidates the old value immediately.
