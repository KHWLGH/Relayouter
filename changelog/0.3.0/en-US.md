# 0.3.0 - 2027-01-02

**English** | [简体中文](zh-CN.md)

Relayouter 0.3.0 reorganizes model management. Choose which models to offer in **供应商** (Providers), manage the global list in **网关** (Gateway), and switch each client’s main model in **Agents** or the tray.

## Fetch and configure models

- Fetch a list or enter model IDs when adding a provider. When editing a connection, preview models with the URL and headers in the form, then continue editing your model draft after saving the connection.
- Fetch results highlight new models. If models from the previous list are missing, you can review them before saving. If some keys fail, Relayouter keeps their previous models when it can identify which key supplied each one.
- **模型设置** (Model settings) shows the list and details side by side in wide windows. Use the arrows to switch models in narrow windows. Preview aliases, enter context and output limits directly, and use **已修改** (Modified) to review changes to reasoning levels, prices, and request options.
- Right-click a model to toggle image input or choose a supported API protocol. Save model settings together with your picks.
- Reverting a value by hand updates **已修改** when you leave the editor. After switching modes and providers, return to **仅所选** (Selected only) to resume typing an ID you have yet to add.

## Choose models and control visibility

- Fixed early truncation of model names and an overlap between the **…** button and the border on hover. Model chips now wrap according to the width of the text they display.
- Agents and the tray share a model picker. Larger popups and a wider tray panel put model names and sources on separate lines. Search by name or ID, switch from favorites or recent models, and check context windows, rate changes, and load.
- Show or hide models globally under **网关 → 模型列表** (Model list). Each client also has its own filters and ordering under **Agents → 模型列表**. Hidden models remain accessible by ID. Use gateway key permissions to restrict access.

## Keep your model settings

- Restore previous picks and matching rules after switching selection modes. Changing a model ID mapping updates related references and flags conflicts with an existing ID.
- Local snapshots and encrypted backups include saved picks, offline model lists, favorites, and recent models. Older backups that lack these records preserve your local copies. Save drafts before migrating.
- Importing an encrypted backup merges favorites and recent models with local entries. Explicit model visibility choices in the backup take precedence for each client.
- Rolling back from **快照记录** (Snapshot history) restores the previous keys for affected providers, clearing keys where there were none. The preview lists providers added by the restore that rollback will remove. Rollback stops if an affected provider has since changed.

## Open plugin pages

- Fixed an issue where some plugins treated the desktop app as a remote browser and asked you to upgrade Magpie. These pages can now connect to the local service declared by the plugin.
- If a plugin needs Bun to start its local service and the runtime is missing, click **下载 Bun 并打开** to download Bun and open the page. If you already started the service separately, click **服务已启动，直接打开** to skip the download.
