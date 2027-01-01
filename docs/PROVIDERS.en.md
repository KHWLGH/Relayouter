[← User guide](README.en.md) · [简体中文](PROVIDERS.md)

# Providers and accounts

Several clients can share a provider. Sign in with a subscription, add an API key, or connect a local server, then [enable models](#enable-models) under **可用模型**.

## Sign in with a subscription

1. Under **供应商** (Providers), click **登录订阅** and search for your service. Enabled plugins can add sign-in options.
2. Authorize the app in your browser. For device sign-in, copy the code from Relayouter into the browser.
3. Return to **供应商 → 订阅账号** (Subscription accounts). Give accounts nicknames to tell them apart under **用量 → 额度** (Usage → Quotas).

If the panel reports that the callback port is unavailable, finish authorization and paste the full URL from the browser into **回调地址**. For Codex, you can also choose **改用设备码** (Use a device code). To pick your own browser, enable **登录时仅显示链接** (Show link only) under **设置 → 通用**.

When [importing from Magpie](MIGRATION.en.md#choose-what-to-import), select **登录与账户状态** separately to bring over sign-ins.

For personal Google subscriptions, see [Google’s migration notes for Gemini CLI and Antigravity CLI](https://github.com/google-gemini/gemini-cli/discussions/28017). For a Gemini API key, follow the steps below.

## Use an API key

Click **添加供应商** (Add provider). Search by service name, alias, ID, or domain. Pick the preset, paste the key into **API Key**, and click **添加供应商** again.

![OpenAI preset with a name, ID, URL, and empty API key field](screenshots/provider-openai.png)

If a reseller issued the key, use its URL. [Set up a custom endpoint](#custom-endpoints) if it has no preset. For a Google AI Studio key, choose **Google Gemini**. The project that owns the key determines available models, quotas, and [billing](https://aistudio.google.com/docs/billing).

## Connect a local model

Start your inference server and open **添加供应商 → 本地服务** (Local services).

| Preset | Default server URL | Before connecting |
| --- | --- | --- |
| Ollama | `http://localhost:11434` | Start the service and download a model. |
| LM Studio | `http://localhost:1234` | Start the local server and make sure it can load the model. |

If you changed the port, update **服务器地址**. Enter the scheme, host, and port. The preset supplies the paths. Leave the key blank if the server accepts unauthenticated requests.

Save and click **拉取模型** (Fetch models). Keep the tag after the colon in Ollama model names.

These addresses let Relayouter reach your local server. To use other gateway models in an app that only speaks Ollama, give the app [Relayouter’s address](GATEWAY.en.md#app-settings).

## Custom endpoints

Choose **添加供应商 → 自定义** (Custom) and enter a name. Match the path in the provider’s sample request to **主协议** (Primary protocol) and the API URL below.

| Sample request path | Protocol | Example API URL |
| --- | --- | --- |
| `/v1/chat/completions` | Chat | `https://api.example.com/v1` |
| `/v1/responses` | Responses | `https://api.example.com/v1` |
| `/v1/messages` | Anthropic | `https://api.example.com` |
| `/v1beta/models/…:generateContent` | Gemini | `https://api.example.com/v1beta` |
| `/v1/systemone` | System One (decision model) | `https://api.example.com/v1` |

Keep required path prefixes such as `/proxy/v1`. Use **更多地址** to enter different URLs for different protocols. Before changing an address, check which keys and headers the new server will receive.

![Custom provider form with a protocol selector, API URL, key, and probe](screenshots/edit-provider.png)

Enter a model ID under **协议探测** (Protocol detection) and click **开始探测**. Relayouter may try several protocols, and the provider may charge for each request. To test multiple models, separate their IDs with commas and click **逐个探测**. System One accepts one model per probe.

Press `Ctrl+K` in the main window and search for **代理管理** to configure a separate proxy for each service.

## Enable models

Open **供应商列表** and make sure the service is on. Under **可用模型**, click **拉取模型**, press `Ctrl+F` to find a model, and check its box. **测试模型** sends a request using the current account.

![The Set as main model menu lists Codex and OpenCode](screenshots/models.png)

A checked box on the left enables a model. The right side shows which clients have it set as their main model. Click **设为主模型** (Set as main model) or the current client names to choose from multiple clients. If only one client is available, the button names it directly.

In the model row’s **… → 复制** menu, **复制模型 ID** copies the provider’s name for the model. **复制网关模型 ID** includes the provider prefix. If a gateway key has restrictions, use an ID from [the list returned for that key](GATEWAY.en.md#list-available-models).

Choose **系列最新** to follow the newest version in a family. Under **自选**, pin specific IDs or add matching rules such as `gpt-*`. Confirming a switch to another scope clears those IDs and rules.

### Missing models

- **Missing from the provider.** Switch to **显示全部** (Show all) and clear the search. If you see **拉取已关**, check **停用模型列表拉取**. Use **添加** to enter a known ID by hand.
- **Available from the provider but missing in the client.** Check that the model is enabled and the scope isn’t **仅统计** (Statistics only). Review the [client list](ROUTING.en.md#customize-the-model-list) and [gateway key permissions](GATEWAY.en.md#restrict-access).
- **Only chat models appear.** [Query by type](GATEWAY.en.md#query-by-model-type) for image, embedding, or audio models.
- **The test fails.** Check account access, protocol, and model ID against the service’s examples. Resellers may use different names.

Model IDs and context limits are available from [OpenAI](https://developers.openai.com/api/docs/models) · [Claude](https://platform.claude.com/docs/en/models/overview) · [Gemini](https://aistudio.google.com/docs/models) · [DeepSeek](https://api-docs.deepseek.com/quick_start/pricing/).

## Manage multiple keys

Under **供应商 → 上游密钥** (Provider keys), open **更多** to test or replace a key, make it the preferred key, or see requests. Click the eye to reveal the key. It hides again after 30 seconds, when focus changes, or when you leave the page.

**逐把测试** calls the provider with each enabled key. **测试匹配** tests only enabled keys in the filtered results.

Right-click a key and choose **临时停用** to pause it for 1, 4, 12, or 24 hours. Pausing the preferred key makes the next enabled key the preferred one. The original key becomes a fallback when the pause ends. If only one key is enabled, enable another first or use the clock beside the provider to pause the entire provider.

Under **路由与权限 → 可用 Agent**, assign a key or subscription to a client. Select **跟随路由策略** to resume automatic selection. For manually connected apps, set the account scope on the [gateway key](GATEWAY.en.md#restrict-access).

Open **编辑上游密钥** (Edit provider key) or **订阅账号** (Subscription account) to choose which models a key or account can serve.

- **模型范围** (Model selection) follows the provider by default. Switch to **自选模型** to search and select multiple models. When available, **选中可用** adds models from the last list returned for that key, keeping your existing selections. Before saving, review any models that may lose their last available account.
- **额外模型** (Extra models) accepts model IDs that this key or account supports but the provider does not list. They work independently of the selected models. Removing the last entry for an extra model may make it unavailable.

## Balances and budgets

| Limit | Setting | At the limit |
| --- | --- | --- |
| Entire provider | 上游密钥 → 预算 | Skip the provider |
| One provider key | Right-click → 消费上限 | Skip the key |
| One app | 网关 → 网关密钥 → 添加限额 | Restrict requests using that gateway key |

Daily, weekly, and monthly caps on spending and token use can apply together. Weekly budgets reset on Monday. Token limits count regular input, output, and cache writes by default. You can include cache reads. Individual keys support daily, monthly, and lifetime spending caps. CNY amounts use the exchange rate in effect when you save. See progress and related requests under **用量 → 额度 → 预算与密钥限额**.

**If the provider has a balance API**, test the preferred key under **上游密钥 → 余额查询**. For a custom endpoint, choose GET or POST, a polling interval, and a field. For example, use `$data.balance` for a balance at `data.balance`. Set **独立余额账号** on the key if the lookup needs separate credentials.

**To track a balance yourself**, right-click a key and choose **手动余额**. Enter the amount, reset period, or expiring credits. The tray and quota page mark estimates with ≈. Relayouter deducts usage at model prices from the starting time, spending credits that expire soonest first. Recalibrating resets the starting time. Changing currency clears expiring credits in the previous currency.
