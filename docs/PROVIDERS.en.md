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

1. Click **拉取模型** to refresh the list. For standard API providers, **模型列表变更** (Model list changes) lets you review a refresh that would remove enabled models or change your selection policy. Subscription accounts and plugins use Magpie’s built-in refresh and update directly. Relayouter keeps a record of your picks if the provider temporarily delists them.
2. Press `Ctrl+F` to search by name, alias, or ID. Click the funnel icon in the search box to open **分类** (Filters). Choose any combination of **每系最新** (Latest in each family), **免费模型** (Free), **近 7 天新增** (New in the last 7 days), **支持图片** (Image input), and **支持推理** (Reasoning). Models must match all selected filters. Searches and filters leave your settings unchanged. Pressing `Ctrl+F` keeps the current filters.
3. A check mark indicates an enabled model. Click a model to enable or disable it. To add unlisted models, enter one or more IDs at the bottom and press `Enter` or click **＋** inside the field.

Relayouter saves rapid changes together. You can switch providers immediately. When you quit normally, Relayouter waits for pending saves across all providers. If any changes still need attention, choose **继续编辑** (Continue editing) to keep them and return to the app. Choosing **放弃修改** (Discard changes) to quit discards pending changes.

If a provider shows a warning, open **可用模型** and hover over the message to see the affected models and the reason.

- **未保存** (Unsaved) means the provider changes are still pending. If the configuration is unchanged, click **重试** (Retry) or keep selecting models to save the changes together. If you see **配置已变化** (Configuration changed), review the pending changes. **放弃修改** clears this provider’s pending changes so you can select models from the updated list.
- **客户端未同步** (Client selections not synced) means the provider changes were saved. **重试** only adds missing models to client lists that use this feature. Existing client selections stay in place.

When you customize the default list, other enabled models stay enabled. During the same session, restoring the original selection restores its policy if the list and settings are otherwise unchanged. Default lists continue to follow the provider, and imported fixed lists stay fixed. This also works after switching to another provider and back.

![Two enabled models with check marks and a funnel icon at the right of the search box for filtering](screenshots/models.png)

Hover over **可用模型** to see how many models are enabled and how many are in the list. After searching or filtering, hover over the funnel icon to see how many models match. When you open the list or change a filter, enabled models appear first. Each model appears once, and the order stays stable as you click. If the list includes multiple vendors, click a vendor heading to collapse or expand its models. In wide windows, **展开模型列表** hides the key or account pane until you click **恢复双栏**.

To enable or disable models in bulk, open **…** beside the search box and check the action and count. Bulk actions skip collapsed groups. When you deselect the last manually selected model and have no matching rules or models awaiting relisting, Relayouter asks you to switch to **仅看用量** (Usage only). Confirming stops the provider from serving models and turns off any rules that automatically add new models. Leaving this mode also restores models added through individual accounts or keys.

### Existing selections and rules

- Imported **每系最新** and **仅免费** (Free only) policies continue to follow the provider’s list. If you change the selection, **转为手动选择** (Switch to manual selection) asks for confirmation. Relayouter keeps the current set and applies your change.
- Click a model marked **自动匹配** or open **… → 匹配规则** (Matching rules). Enter one pattern per line, such as `gpt-*`. Saving preserves manually added IDs. If you have **自动加入** rules, refreshing the list adds new models that match. To stop this, check **关闭自动加入** and save.
- Manage models marked **由账号或密钥单独添加** under **额外模型** for that account or key. In **… → 在客户端列表中**, show all models, hide group members, or list only routing groups. Use the [gateway model list](GATEWAY.en.md#manage-the-gateway-model-list) to adjust visibility across providers.

### Change a connection

Click **编辑** beside the provider’s name. Fetching models uses the address and headers in the form and the enabled keys. If you changed the address or proxy, verify the destination before authorizing the request. Click **拉取模型** to review the new list and see which models will stop being served. Click **保存** to update the connection and list together. The same rules for automatically adding models and restoring delisted picks apply here and in **可用模型**. To keep the old list, click **移除拉取结果** before saving. Some authentication methods require you to save the connection first and then fetch the list under **可用模型**.

If the provider has one key, open **替换密钥** (Replace key) directly in the editor. Save or discard any connection edits first. For multiple keys, replace them individually under [provider keys](#manage-multiple-keys).

To clear a cached list, choose **… → 忘记已拉取列表** in **可用模型**. Your picks, rules, and per-model settings are preserved.

### Adjust model settings

Right-click a model to toggle **图片输入** (Image input) or choose **模型 API 协议** when the provider offers several protocols. Both changes take effect immediately. Hover over a model to see its full name and ID.

Right-click a model and choose **模型设置** to edit it individually. To edit several enabled models together, open **模型设置** at the bottom of **可用模型**. Select a model on the left in a wide window, or use the arrows beside the search box in a narrow window.

1. Preview the display name beside **模型别名** (Alias). Choose the request protocol and image input setting. Enter limits such as `128k` or `1m` for context and output, or leave them blank to restore the defaults. Input and output modalities and the maximum context window appear when available.
2. If the provider omits a reasoning level it accepts, check it under **支持的推理等级** (Supported reasoning levels). Click **沿用供应商列表** to restore the provider’s list. **协议与能力 → 推理等级** determines which levels clients can request. Only check **支持快速模式** if the provider supports Fast. Existing speed preferences may take effect again and incur extra charges.
3. Under **协议与能力**, adjust service speed or pricing. Open **模型关联** to link an equivalent model or choose an upstream provider for an OpenRouter model. Use **模型参数** for the system prompt, proxy, note, and request headers where supported.
4. Click **已修改** (Modified) to review models with changes. **撤销模型设置** restores the current model’s last saved settings and keeps other edits intact. Click **保存** in **模型设置** to apply all edits.

**重置单模型设置** clears the current model’s overrides while keeping its ID mapping, task, and selection. Changing **模型 ID 映射** also moves references. Save or discard other edits before opening this command from **协议与能力** or a model’s context menu. Choose another ID if the destination already has settings. If a warning reports a partial migration, check the active ID and the affected lists before retrying.

Open **… → 非聊天模型** (Non-chat models) beside the model search box to browse or search by task, including image and video generation, embeddings, reranking, audio, and decisions. If the provider only offers non-chat models, the list shows a shortcut. Uncheck a model and save to hide it from the corresponding picker. Where supported, right-click a model and select **模型用途** to change its task. Providers with a compatible Decisions endpoint also offer **添加决策模型 ID** to add models.

To add an enabled model to a new or existing custom routing group, right-click it and choose **添加到路由组**. Decision models are excluded. Review the members and save the group to apply the change.

### Copy and test models

Right-click a model or open **… → 复制** beside it. **复制模型 ID** copies the provider’s ID. **复制网关模型 ID** includes the provider prefix. If a gateway key has restrictions, use an ID from [the list returned for that key](GATEWAY.en.md#list-available-models).

Tests send real requests and may incur charges. Right-click a model and choose **测试此模型**, or choose **测试已选模型** under **…** beside the search box. By default, **测试已选模型** tests every enabled key, even when only one model matches the filters. Check the number of requests before confirming, or switch to **自动选择** or a single key. You can also test accounts individually and filter the results. Where supported, right-click a model and select **模拟 Codex 测试** or **模拟 Claude Code 测试** to use that client’s request format and the client headers recorded by the gateway. With the built-in gateway running, some accounts support **核对实际回答模型** to check which model replied.

In **非聊天模型**, right-click a supported image, embedding, or reranking model and select **测试此模型**. An image test requests one generated image. If the image endpoint does not support the model, Magpie may retry through the chat endpoint.

After testing with **自动选择** (Automatic), hover over a model to see its result. On the results page, click **停用失败模型** (Disable failed models) and review the list before confirming. Untested, skipped, or queued models stay selected, as do models added by rules, individual accounts, or keys. Tests targeting specific keys or accounts leave the model selection unchanged.

### Missing models

- **Missing from the provider.** Clear the search and click **清除筛选** (Clear filters). If you see **拉取已关**, check **停用模型列表拉取**. Enter a known ID at the bottom to add it manually.
- **Available from the provider but missing in the client.** Check that the model is enabled and that the provider is outside **仅看用量** mode. Review the [gateway list](GATEWAY.en.md#manage-the-gateway-model-list), [client list](ROUTING.en.md#customize-the-model-list), and [gateway key permissions](GATEWAY.en.md#restrict-access).
- **Only chat models appear.** Check your selections in **非聊天模型** or [query the gateway by type](GATEWAY.en.md#query-by-model-type).
- **The test fails.** Check account access, protocol, and model ID against the service’s examples. Resellers may use different names.

Model IDs and context limits are available from [OpenAI](https://developers.openai.com/api/docs/models) · [Claude](https://platform.claude.com/docs/en/models/overview) · [Gemini](https://aistudio.google.com/docs/models) · [DeepSeek](https://api-docs.deepseek.com/quick_start/pricing/).

## Manage multiple keys

Under **供应商 → 上游密钥** (Provider keys), open **更多** to test or replace a key, make it the preferred key, or see requests. Click the eye to reveal the key. It hides again after 30 seconds, when focus changes, or when you leave the page.

**逐把测试** calls the provider with each enabled key. **测试匹配** tests only enabled keys in the filtered results.

Right-click a key and choose **临时停用** to pause it for 1, 4, 12, or 24 hours. Pausing the preferred key makes the next enabled key the preferred one. The original key becomes a fallback when the pause ends. If only one key is enabled, enable another first or choose **… → 临时停用供应商** beside the provider’s name to pause the entire provider. Choose **供应商请求记录** in the same menu to view requests for this provider.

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
