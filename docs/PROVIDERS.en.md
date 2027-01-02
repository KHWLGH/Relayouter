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

Click **添加供应商** (Add provider) and search by name, alias, ID, or domain. Select a preset, check the API URL, and paste your API key. You can fetch the list or enter IDs under **可用模型** before clicking **添加供应商** to save everything together.

![OpenAI preset with a name, ID, URL, and empty API key field](screenshots/provider-openai.png)

If a reseller issued the key, use its URL. [Set up a custom endpoint](#custom-endpoints) if it has no preset. For a Google AI Studio key, choose **Google Gemini**. The project that owns the key determines available models, quotas, and [billing](https://aistudio.google.com/docs/billing).

## Connect a local model

Start your inference server and open **添加供应商 → 本地服务** (Local services).

| Preset | Default server URL | Before connecting |
| --- | --- | --- |
| Ollama | `http://localhost:11434` | Start the service and download a model. |
| LM Studio | `http://localhost:1234` | Start the local server and make sure it can load the model. |

If you changed the port, update **服务器地址**. Enter the scheme, host, and port. The preset supplies the paths. Leave the key blank if the server accepts unauthenticated requests.

Under **可用模型**, click **拉取模型** (Fetch models) and select models from the list, or enter IDs manually. Keep the tag after the colon in Ollama model names.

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

![Custom provider form with options to fetch models or add IDs after entering the URL and key](screenshots/edit-provider.png)

Enter a model ID under **协议探测** (Protocol detection) and click **开始探测**. Relayouter may try several protocols, and the provider may charge for each request. To test multiple models, separate their IDs with commas and click **逐个探测**. System One accepts one model per probe.

Press `Ctrl+K` in the main window and search for **代理管理** to configure a separate proxy for each service.

## Enable models

Select a service in **供应商列表** and open **可用模型** (Available models). This controls which models the provider offers to the gateway. To change a client’s main model, use **Agents → 快捷切换** or the [tray](ROUTING.en.md#switch-models-from-the-tray).

1. Click **拉取模型**. Results usually go straight into your draft. If previously listed models are missing or some keys could not be read, review **模型列表变更** (Model list changes) and click **应用到草稿** (Apply to draft). Subscriptions, plugins, and sources used only for routing decisions refresh the local cache directly when there are no pending edits.
2. Press `Ctrl+F` to search by name or ID. A dashed outline indicates a default model. Click one to switch to **仅所选** (Selected only). Check marks indicate your picks. Select all models from a vendor, or enter one or more IDs at the bottom and press `Enter` or click **保存** directly.
3. Check the count and click **保存**. Relayouter saves the list you just fetched. Models you unchecked stay unchecked across refreshes. Your draft survives switching providers or pages. Click **取消** to discard it.

If another window has edited per-model settings, review the affected models under **批量 → 核对外部修改**. Click **应用到草稿** to use the saved values for conflicting settings while keeping the rest of your edits and the list preview. Review the result before saving.

![Two of four OpenAI models selected, with an unsaved indicator on the left and Cancel and Save at bottom right](screenshots/models.png)

On first use, **新发现** (Newly discovered) highlights models the source added in the last seven days. Later it highlights additions since the last list you reviewed. Selecting a model or saving the list clears the corresponding markers. Your picks and newly discovered models stay visible even when a long custom list is collapsed. Click **显示其余模型** to reveal the rest, or search the full list directly. Click a vendor heading to collapse or expand its models. In wide windows, **展开模型列表** hides the key or account pane until you click **恢复双栏**.

When editing an existing provider, click **预览模型列表** to query the URL and headers in the form using enabled keys. If the address or proxy has changed, verify the destination before allowing the request. Some authentication methods require you to save the connection before fetching models under **可用模型**.

When available, **保存连接后带回模型草稿** (Keep the preview as a draft after saving the connection) is checked by default. After saving the connection, review the draft under **可用模型** and click **保存** to apply your picks. To preview only, clear the checkbox or close the preview.

To clear the cached list, choose **批量 → 忘记已拉取列表** under **可用模型**. Your picks, rules, and per-model settings are preserved.

**供应商列表** uses the provider’s default selection. **每系最新** selects the newest model in each family. **仅免费** selects free models, and **仅看用量** stops serving models. If this would turn off every active model, Relayouter asks for confirmation when you save. Return to **仅所选** to restore saved IDs and rules. Entering a new ID while using a default selection keeps the models currently offered. To retrieve an earlier custom selection, choose **批量 → 切换到上次自选**. Edit IDs and patterns such as `gpt-*` separately under **匹配规则**. Relayouter keeps a recovery record for temporarily delisted picks.

Right-click a model to toggle **图片输入** (Image input) or choose a request protocol under **模型 API 协议** when available. Both changes go straight into the draft. Hover over a long name to see the full name and ID.

Open **模型设置** (Model settings) at the bottom of **可用模型** to edit several models in one session. Select a model on the left in a wide window, or use the arrows beside the search field in a narrow window. To edit just one model, right-click it and choose **模型设置**.

1. Preview the display name beside **模型别名** (Alias). Choose the request protocol and image input setting. Enter limits such as `128k` or `1m` for context and output, or leave them blank to restore the defaults.
2. Under **协议与能力**, set reasoning levels, service speed, or prices. Open **模型关联** to link an equivalent model or choose an upstream provider for an OpenRouter model. Use **模型参数** for the system prompt, proxy, note, and request headers where supported.
3. Click **已修改** (Modified) to review only models with changes. **撤销模型设置** restores the current model’s last saved settings and keeps other drafts intact. You can also undo edits to a model that disappeared after a refresh. Click **应用到草稿**, then **保存** in **可用模型**.

**重置单模型设置** clears the current model’s overrides while keeping its ID mapping, task, and selection. After confirming, apply the change to the draft and save.

Changing **模型 ID 映射** also moves references. Save or discard other edits before opening this command from **协议与能力** or a model’s context menu. Choose another ID if the destination already has settings. If a warning reports a partial migration, check the active ID and the affected lists before retrying.

If the provider omits supported reasoning levels, open **补充模型能力** (Model capabilities) beside the model ID. Select the levels the provider accepts, or use **沿用供应商列表** to restore the listed levels. Only check **支持快速模式** if the provider supports Fast. Existing speed preferences may take effect again and incur extra charges.

In **非聊天模型** (Non-chat models), browse or search by task, including image and video generation, embeddings, reranking, audio, and decisions. Uncheck a model to hide it from the corresponding picker. Where supported, right-click a model and select **模型用途** to change its task. You can also add saved, enabled models to routing groups from this menu, except for decision models. Providers with a compatible Decisions endpoint also offer **添加决策模型 ID** to add models. Click **应用到草稿**, then save in **可用模型**.

To add a saved, enabled model to a new or existing custom routing group, right-click it and choose **添加到路由组**. Review the members and save the group to apply the change.

Under **在客户端列表中**, show all models, hide group members, or list only routing groups. Use the [gateway model list](GATEWAY.en.md#manage-the-gateway-model-list) to adjust visibility across providers.

Right-click a model or open **… → 复制**. **复制模型 ID** copies the provider’s ID. **复制网关模型 ID** includes the provider prefix. If a gateway key has restrictions, use an ID from [the list returned for that key](GATEWAY.en.md#list-available-models).

Tests send real requests and may incur charges. Click **测试模型** to choose a target, or use **批量** to test selected models. A batch with multiple models tests each enabled key by default. Check the number of requests before confirming, or switch to **自动选择** or a single key. You can also test accounts individually and filter the results. Where supported, right-click a model and select **模拟 Codex 测试** or **模拟 Claude Code 测试** to use that client’s request format and the client headers recorded by the gateway. With the built-in gateway running, some accounts support **核对实际回答模型** to check which model replied.

In **非聊天模型**, right-click a supported image, embedding, or reranking model and select **测试此模型**. An image test requests one generated image. If the image endpoint does not support the model, Magpie may retry through the chat endpoint.

After testing with **自动选择** (Automatic), hover over a model to see its result. **只选可用** unchecks models whose latest test failed in the draft. Untested, skipped, or queued models stay selected, as do models added by rules or individual accounts. Tests targeting specific keys or accounts leave the model selection unchanged.

### Missing models

- **Missing from the provider.** Switch to **显示全部** (Show all) and clear the search. If you see **拉取已关**, check **停用模型列表拉取**. Enter a known ID at the bottom to add it manually.
- **Available from the provider but missing in the client.** Check that you saved your picks and that the scope isn’t **仅看用量** (Usage only). Review the [gateway list](GATEWAY.en.md#manage-the-gateway-model-list), [client list](ROUTING.en.md#customize-the-model-list), and [gateway key permissions](GATEWAY.en.md#restrict-access).
- **Only chat models appear.** Check your selections in **非聊天模型** or [query the gateway by type](GATEWAY.en.md#query-by-model-type).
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
