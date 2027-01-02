[← User guide](README.en.md) · [简体中文](ROUTING.md)

# Models and routing

Assign a model or a routing group to each client. Changes to a group’s members or priorities apply to every client that uses it.

## Switch models from the tray

By default, left-clicking the tray icon opens the quick panel with up to three clients. Click **全部** (All) or press `Ctrl+K` for the full list. In the main window, press `Ctrl+K` and search for **切换模型** (Switch models). Reorder or hide clients in **Agents → 排序与显示**.

Select a client, then press `Ctrl+F` under **主模型** (Main model) to search by name, ID, provider, or group. Separate keywords with spaces. **Agents → 快捷切换** uses the same picker. Wide windows show it on the right.

| Model picker action | Shortcut |
| --- | --- |
| Move up or down, wrapping at either end | `↑`, `↓` or `Ctrl+P`, `Ctrl+N` |
| Move by page or jump to the first or last row | `Page Up`, `Page Down` or `Home`, `End` |
| Choose the highlighted entry or expand a collapsed row | `Enter` |
| Cancel a confirmation or go back in the tray | `Esc` |

Exact names and IDs appear first. Typing `gpt63` also finds IDs containing `gpt-6.3`. An alias and its dated version from the same source may share one entry. Search for the full ID to find a specific version.

![OpenCode lists gateway and direct connections for DeepSeek Flash, each with a star for favorites](screenshots/tray-models.png)

The source below each model name distinguishes identical names. The checked DeepSeek Flash entry uses the gateway. The **直连** (Direct) entry connects to the provider directly. When available, each row shows tags, the context window, rate changes, and load. Hover over a model for details.

Click the star to save a favorite. Use the left rail to browse favorites, recent models, direct connections, providers, or routing groups. With the search box empty, **全部模型** (All models) puts the current model first. Select a provider to see its models in the order you set for the client. **最近使用** keeps up to 20 models you successfully switched to.

Gateway options using the client’s signed-in account may appear under **同一账号的网关模型**. Expand the row or search directly. If a search has no results, follow the hints to check the provider, gateway, or client model list. You can confirm a switch to restore a group hidden from this client. If a group is off or has no available members, resolve that under **路由组** first.

Choosing a gateway model can connect the client automatically. A default model, direct connection, or manually entered ID may disconnect it. Review the confirmation before switching. To restore the client’s original settings, cancel and choose **断开接入** (Disconnect). For fields that accept custom IDs, click **使用输入的模型 ID** to use what you typed. `Enter` acts on the highlighted row.

Extra charges may apply for faster service. Use the lightning button beside a gateway model to enable **快速** (Fast) or **极速** (Ultra) for this client without changing its main model. When you clear this preference, the model’s own setting or the Codex service tier may still apply.

Reasoning effort options depend on the model. Drag the **推理强度** slider and release it to save. Use the arrows for single steps or `Home` and `End` to jump to either end. Some clients load changes on restart or when you start a new conversation. Check **最近请求** to see which source handled the latest request.

The panel shows your selection immediately. Relayouter rechecks the client configuration and available choices before saving and reloads the actual settings if the write fails. If the switch fails after automatic connection and the configuration has changed again, Relayouter keeps the connection and prompts you to check it. Press `Ctrl+R` in the tray to rescan clients.

### Customize the model list

In **Agents**, select a client and open **模型列表**. Group entries by provider or model vendor and check the models and groups to display. In narrow windows, use **…** to change the grouping. The checkbox next to a group controls its members. In **已显示** (Visible), unchecked rows stay in view temporarily so you can undo the change.

During a search, **全部隐藏** (Hide all) and **全部显示** (Show all) affect only matches. Click again within five seconds to confirm. Check a model marked **未列出** (Unlisted) to include it in this client’s list. Models in use are protected. Clear the search and switch to **排序** to drag visible models into order, or focus a row and press `Alt+↑` or `Alt+↓`. Click **移到列表首位** to move a model straight to the top.

Changes save automatically and update the tray picker and the client’s `/v1/models` response. Configuration directories and WSL instances of the same client share this list. Switching selection modes preserves choices for temporarily offline models. If another window changed the list, refresh and try again.

Turn on **只显示我勾选的模型** (Show only my selections) to require an explicit choice for new models. To include models you subsequently select by hand at the provider, turn on **自动加入在供应商中勾选的模型**. In narrower windows, look under **…** in the upper right.

![Codex model list grouped by provider, with labels for models in use and models hidden globally](screenshots/agent-model-list.png)

Click **全局隐藏** beside a model to open the [gateway model list](GATEWAY.en.md#manage-the-gateway-model-list). Restoring global visibility preserves each client’s own hidden models. When a provider hides grouped models, a member can still appear separately for a client that cannot see the corresponding group.

Existing conversations can still request a hidden model by ID. To restrict access, use **可用 Agent** on the provider or [gateway key permissions](GATEWAY.en.md#restrict-access).

### Models for different tasks

- **Claude Code** lets you assign models to tiers such as Haiku, Sonnet, and Opus in **高级设置** (Advanced settings). Choose **跟随主模型** to use the main model.
- **Codex** uses **高级设置 → 子 Agent 默认模型** when the parent leaves a subtask’s model unspecified. Under **快捷切换**, **子 Agent 路由模型** tells the gateway to honor the requested model, follow the main model, or use a fixed model. Changing this option clears the subagent default.
- **Apps and scripts** can send a different model ID for each task. Use [aliases](GATEWAY.en.md#keep-a-stable-model-name) for stable names that point to different groups.

Under **设置 → 模型与路由**, search by name, provider, or model ID to find models for each task. **视觉模型** (Vision model) describes images when the main model cannot read them. **图像生成模型** (Image generation model) creates images. Codex’s built-in drawing tool has a separate model selection under **Agents → Codex → 高级设置**.

Under **供应商 → 可用模型**, right-click a model and choose **模型设置**. Adjust **图片输入** (Image input) and add any missing levels the provider accepts under **支持的推理等级** (Supported reasoning levels). Then use **协议与能力 → 推理等级** to choose which levels clients can request. Click **保存** in **模型设置**.

Some providers also offer **模型用途** (Model purpose) in the context menu. Check that the provider supports the API before choosing image generation, video generation, text to speech, or speech to text. Choose **自动识别** to clear the override.

### Configure web search

The selected service receives your queries and API keys. Verify any custom endpoint before you use it. Each service queried in parallel may charge separately.

Open **搜索 API** under **设置 → 模型与路由 → 联网搜索**, or press `Ctrl+K` and search for **搜索 API**. Add a service and set its position in the list. Open its details to add, reorder, or disable keys. Select services in **并行搜索** (Parallel search) to combine results.

With the built-in gateway running, confirm **测试搜索** to send the query `magpie` to that service. For Tavily, **查询额度** checks usage for each enabled key. Both actions send requests once confirmed, even for a disabled service.

## Distribute requests across accounts

Under **上游密钥** or **订阅账号**, open **路由与权限**. Choose **轮询** to rotate accounts, **用量最少** to favor the account with the lowest usage, or **按剩余额度分配** to allocate requests by remaining quota.

Pin a client to an account under **可用 Agent**. Select **跟随路由策略** to resume automatic selection. **仅限所选** (Selected only) limits which clients can use the provider.

Under **路由与权限 → 并发与排队**, set concurrent requests per account or key, queue size, and maximum wait. Use **并发上限** on an individual account or key to override the limit. With queuing disabled, the gateway tries other available members. If none are available, the request may return HTTP 429.

Expand **速率、会话与首字等待**. Set **窗口请求上限** to 100 and **滑动窗口（分钟）** to 300 to allow each account or key up to 100 requests in any five-hour window. At the limit, the gateway tries another available member. Set both values to 0 to disable this limit.

With **加权分配** (Weighted routing), set relative weights under **订阅账号 → 路由权重**. When both accounts are available, an account with weight 2 should receive roughly twice as many requests as one with weight 1. [Model selection](PROVIDERS.en.md#manage-multiple-keys), [usage caps](ACTIVITY.en.md#account-quotas), and pinned clients can change the actual shares. Saving a weight leaves the routing strategy unchanged.

## One model from several providers

When a provider and a reseller offer the same model, check **供应商 → 路由组** for a group marked **自动发现** (Auto-discovered). If **成员与优先级** lists both sources, select the group as the client’s main model. For a single source, select the model labeled with that provider.

Manually connected apps can find groups starting with `auto/` in [the model list](GATEWAY.en.md#list-available-models). Use the full ID returned for the key. If the two IDs differ substantially, you may need to build a group yourself.

### Manage discovery and group order

Open **路由组管理** under **供应商 → 路由组**, or press `Ctrl+K` and search for **路由组管理**.

- **调整组顺序** changes the order in which the gateway lists models for clients. Drag groups or use the arrows, then click **保存**. Member priority within each group stays the same.
- **自动创建路由组** can include models from a single source or exclude specific providers. Custom groups and groups you edited manually are preserved.
- **等待与限流** sets the timeout for the first token, how long to wait when all members are busy, and whether to move a rate-limited member to the end. Individual group settings take precedence.

**批量移除** (Bulk removal) deletes the selected custom groups and their rules. Removing all auto-discovered groups also turns off discovery. Hold Shift to select a range. Changing the filter clears the selection. Click **预览影响** to check which settings reference these groups. If a group is still a [fallback](#set-fallback-models) globally or for a provider, replace or remove it in the relevant list and preview the change again. Magpie tries to switch affected Agents to another model. Check other clients and gateway key aliases manually.

Use **已移除的自动组** to allow discovery again for selected groups. They reappear when discovery is on and the sources qualify. This action cannot recover deleted custom rules.

## Create a routing group

An ordered group can switch to a fallback model when the preferred model hits a rate limit. [Enable both models](PROVIDERS.en.md#enable-models) under **供应商**.

You can also press `Ctrl+K` and search for **从模板新建路由组**. Magpie lists templates that work with your available models. Review the members and classifier, then choose **创建路由组**. Duplicate names receive a number. Templates adjust membership as models change. Editing members, rules, routing strategy, or classifier stops automatic updates.

1. Under **供应商 → 路由组**, click **新建路由组** or **创建第一个路由组**. Enter a name. Leave the ID blank to generate one from the name. If the name consists entirely of Chinese characters, enter an ID using Latin letters or digits.
2. Under **添加成员**, search for models or groups. Select one or more entries and click **添加**. Place the preferred model above the fallback. Set **路由策略** to **按顺序** (In order) and save.
3. Choose the group in **Agents → 快捷切换 → 主模型**. Authorized apps can also use the group ID from their model list.

With the built-in gateway running, choose **智能新建** (Draft a group) or **智能编辑** (Revise a saved group). Drafting sends your instructions, model and provider details, group and client lists, and time zone to the drafting model and may incur charges. Editing also sends existing routing rules, which may contain folder paths. Review the target model and the data to be shared before clicking **生成草稿**. Check the members, order, and conditions. The draft takes effect when you save it.

In the editor, use the arrows to reorder members and the switches to temporarily disable them. **批量输入** accepts one model or group ID per line. **只列出路由组，隐藏成员模型** hides individual members from client menus while keeping them available for routing. You can still find hidden models offered by a provider when adding members.

Select **加权分配** to edit each member’s weight. Under **高级设置**, override the first-token timeout and the wait when all members are busy, or use patterns to include and exclude models automatically.

Click **推理强度** beside **成员顺序** to map a requested reasoning level to another level for one member, such as `high` to `xhigh`. Other levels keep their settings. A nested group can choose its own level or receive a fixed one. If the member ID specifies a level, remove that suffix before editing the mapping. Click **应用到草稿**, preview the route, then save the group. Account and key numbers identify candidates only within that preview.

![Ordered routing group with controls to reorder or disable members](screenshots/groups.png)

After saving, change how the group picks members under **分配策略**. Use the arrows to reorder members and the switches to disable them temporarily.

| Goal | Policy |
| --- | --- |
| Try the next available member in order | 按顺序 |
| Rotate among available members | 轮询 |
| Distribute according to weights | 加权分配 |
| Prefer fast responses | 优先速度 |
| Prefer low prices, free models, or both | 优先低价, 优先免费, or 优先免费和低价 |
| Pick one member manually | 手动指定 |
| Choose a model and reasoning effort for each turn | 动态路由 |

For **会话亲和性** (Session affinity), choose **同一会话** to keep a conversation with the same member when possible. **同一轮次** keeps the same member for one turn.

### Dynamic routing and local previews

The classifier receives message content and may incur extra charges. By default, it receives only the image count. Enable **向分类模型发送首张缩略图** to also share a thumbnail of the first image with chat classifiers that support images.

1. Set **路由策略** to **动态路由**, then select a goal and classifier. You can add fallback classifiers in order. Dynamic routing suspends existing conditional rules.
2. Set the minimum tier for the main conversation. Choose whether to escalate automatically or offload auxiliary requests. **Leaving both members and patterns empty saves `*`, which matches all chat models.** To use only specific members, add them and remove any existing `*`.
3. Open **预览草稿路由** to review matches, candidates, and exclusions. After saving, open **路由预览** to see model tiers. Dynamic routing selects a model when a request arrives.

Choose **用近期请求试算** to test rules locally on up to 300 records. The preview uses this group’s history when available and otherwise samples recent requests across groups. It sends no requests and makes no classifier calls. Results flag conditions that require missing message text, full folder paths, or a live intent decision.

## Route by content

A routing rule can give a vision model priority for requests that include screenshots.

1. In a group you created, find **条件路由** under **成员与优先级** and click **添加规则**.
2. Select **优先使用**, choose a vision model, check **带图片**, and click **保存规则**.
3. Start a conversation in a client using this group. Send text alone and then a message with a screenshot. Compare the two model choices under **请求路由**.

![Rule that prioritizes a selected model for messages with images](screenshots/edit-rule.png)

All conditions in a rule must match. For long text to trigger a switch independently, add a separate rule with only **Token 至少**. When several **优先使用** rules match, the first gets priority. Use the arrows to reorder rules.

Limit a rule by client (**仅限 Agent**), time (**限定时段**), or project (**项目目录**). Directory matching requires the client to send its working directory. For overnight windows, select the day the window begins. A **暂停使用** rule can pause a member after a usage threshold. The gateway counts all requests to that model at that provider during the window, including requests from other groups.

You can also expand **条件路由** in **编辑路由组** to add or adjust rules. **应用到草稿** returns to the editor. Click **保存** to apply the rules and member changes together. Intent conditions require a classifier. Classification sends message content to the selected model and may incur charges.

Choosing reasoning effort per turn sends conversation content to the decision model and may incur extra charges. For a group, enable **由分类模型按轮选择推理强度** under **条件路由**. For requests to an individual model, open **协议与能力 → 按轮选择推理强度**, select a decision model or group, and save. When the client requests reasoning, the original model still answers. If the decision fails, the client’s settings apply. To stop decision requests for that model, choose **恢复跟随客户端** and save.

## Set fallback models

Add authorized models or groups under **供应商 → 路由与权限 → 备用模型**. Put them in priority order and save. To share fallbacks across providers, press `Ctrl+K` in the main window and search for **全局备用模型**.

For rate limits, exhausted quotas, or upstream failures, the gateway tries other available accounts at the same provider, then the provider’s fallback models, then global fallbacks. **Once it starts sending the reply to the client, it cannot switch models midstream.**

## Which model answered?

Select a gateway record under **用量 → 请求** and click **路由** (Route) to compare the requested model with the one the gateway used.

<picture>
  <source media="(max-width: 680px)" srcset="screenshots/trace.png" />
  <img src="screenshots/trace-wide.png" alt="A Codex request with two attempts, a rate limit and a successful reply" />
</picture>

The first attempt hit a rate limit (HTTP 429). The gateway switched to the next model in the group, which responded successfully (HTTP 200). **上游尝试** lists the model, status, and duration of each attempt.

The title shows the model the client requested. **改用** explains the switch, and the card on the right shows which model answered. When **计费模型** is present, Relayouter uses that model’s price to estimate the cost.

Under **网关 → 请求路由**, press `Ctrl+F` to search by model, provider, client, or group. For a known request, type `#` followed by the number. Use **历史** to find older records by date, or **… → 模型替换** to filter for model changes.

Filter by **动态路由** or **分类异常**. Open **选模依据** to review the recorded target tier, first choice, escalation reason, classifier latency, and candidate scores. A retry may cause a different model to answer.

## Rate limits

Open **请求路由 → … → 遇到 429**. Press `Esc` to clear any previous search. **暂停更新** freezes the list while the gateway continues serving requests.

- **429 followed by 200** means a later attempt succeeded. Click **关联请求** for usage.
- **If the final status is 429**, check **当时冷却至** (Cooldown until), [account quota](ACTIVITY.en.md#account-quotas), and other available models.
- **网关拒绝** means the gateway rejected the request. Check key limits and **请求设置 → 并发限制**. If **超过限制时直接拒绝** is on, wait for other requests to finish and try again.
