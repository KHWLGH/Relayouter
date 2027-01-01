[← User guide](README.en.md) · [简体中文](ROUTING.md)

# Models and routing

Assign a model or a routing group to each client. Changes to a group’s members or priorities apply to every client that uses it.

## Switch models from the tray

By default, left-clicking the tray icon opens the quick panel. Select a client, then search **主模型** (Main model) by model, provider, or group. Use the arrow keys and press `Enter` to apply. Some clients load changes on restart or when you start a new conversation.

![OpenCode lists direct and gateway connections for DeepSeek Flash](screenshots/tray-models.png)

The source on the right distinguishes models with the same name. In the screenshot, **直连 DeepSeek** connects directly to the provider. The checked **DeepSeek** entry uses the gateway. Check **Agents → 最近请求** to see which source handled the latest request.

The tray home screen lists up to three clients. Click **全部** (All) or press `Ctrl+K` in the tray panel for the full list. In the main window, press `Ctrl+K` and search for **切换模型** (Switch models). Reorder or hide clients in **Agents → 排序与显示**.

### Customize the model list

In **Agents**, select a client and open **模型列表**. Check the models and groups to display. During a search, **全选** and **全不选** affect only matches. **Clear the search before dragging to reorder.** Turn off **自动显示新增的网关模型** to keep the list fixed.

Saving updates the tray picker and the client’s `/v1/models` response. Different configuration directories and WSL instances of the same client share the list.

Existing conversations can still request a hidden model by ID. To restrict access, use **可用 Agent** on the provider or [gateway key permissions](GATEWAY.en.md#restrict-access).

### Models for different tasks

- **Claude Code** lets you assign models to tiers such as Haiku, Sonnet, and Opus in **高级设置** (Advanced settings). Choose **跟随主模型** to use the main model.
- **Codex** uses **高级设置 → 子 Agent 默认模型** when the parent leaves a subtask’s model unspecified. Under **快捷切换**, **子 Agent 路由模型** tells the gateway to honor the requested model, follow the main model, or use a fixed model. Changing this option clears the subagent default.
- **Apps and scripts** can send a different model ID for each task. Use [aliases](GATEWAY.en.md#keep-a-stable-model-name) for stable names that point to different groups.

## Distribute requests across accounts

Under **上游密钥** or **订阅账号**, open **路由与权限**. Choose **轮询** to rotate accounts, **用量最少** to favor the account with the lowest usage, or **按剩余额度分配** to allocate requests by remaining quota.

Pin a client to an account under **可用 Agent**. Select **跟随路由策略** to resume automatic selection. **仅限所选** (Selected only) limits which clients can use the provider.

## One model from several providers

When a provider and a reseller offer the same model, check **供应商 → 路由组** for a group marked **自动发现** (Auto-discovered). If **成员与优先级** lists both sources, select the group as the client’s main model. For a single source, select the model labeled with that provider.

Manually connected apps can find groups starting with `auto/` in [the model list](GATEWAY.en.md#list-available-models). Use the full ID returned for the key. If the two IDs differ substantially, you may need to build a group yourself.

## Create a routing group

An ordered group can switch to a fallback model when the preferred model hits a rate limit. [Enable both models](PROVIDERS.en.md#enable-models) under **供应商**.

1. Under **供应商 → 路由组**, click **新建路由组** or **创建第一个路由组**. Enter a name. Leave the ID blank to generate one from the name.
2. Use **添加成员** to add your preferred model first and the backup second. Set **路由策略** to **按顺序** (In order) and save.
3. Select the group, click **设为主模型**, and choose a client. Authorized apps can also use the group ID from their model list.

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

For **会话亲和性** (Session affinity), choose **同一会话** to keep a conversation with the same member when possible. **同一轮次** keeps the same member for one turn.

## Route by content

A routing rule can give a vision model priority for requests that include screenshots.

1. In a group you created, find **条件路由** under **成员与优先级** and click **添加规则**.
2. Select **优先使用**, choose a vision model, check **带图片**, and click **保存规则**.
3. Start a conversation in a client using this group. Send text alone and then a message with a screenshot. Compare the two model choices under **请求路由**.

![Rule that prioritizes a selected model for messages with images](screenshots/edit-rule.png)

All conditions in a rule must match. For long text to trigger a switch independently, add a separate rule with only **Token 至少**. When several **优先使用** rules match, the first gets priority. Use the arrows to reorder rules.

Limit a rule by client (**仅限 Agent**), time (**限定时段**), or project (**项目目录**). Directory matching requires the client to send its working directory. A **暂停使用** rule takes a member out of rotation during specific hours.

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

## Rate limits

Open **请求路由 → … → 遇到 429**. Press `Esc` to clear any previous search. **暂停更新** freezes the list while the gateway continues serving requests.

- **429 followed by 200** means a later attempt succeeded. Click **关联请求** for usage.
- **If the final status is 429**, check **当时冷却至** (Cooldown until), [account quota](ACTIVITY.en.md#account-quotas), and other available models.
- **网关拒绝** means the gateway rejected the request. Check key limits and **请求设置 → 并发限制**. If **超过限制时直接拒绝** is on, wait for other requests to finish and try again.
