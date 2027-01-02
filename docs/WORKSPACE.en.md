[← User guide](README.en.md) · [简体中文](WORKSPACE.md)

# Library and plugins

**资源库** (Library) holds skills, instructions, and tools for your clients. **插件** (Plugins) add pages, panels, and background features to Relayouter itself.

## Assign skills to a project

Open **资源库 → 技能** (Skills). Click **安装技能** to add a skill or **发现本机资源** to import existing files.

The skill list keeps Magpie’s order by default. You can sort it by source or name. When the skill marketplace provides install counts, you can sort multiple results by installs.

Under **安装技能 → 技能市场**, browse featured skills or search skills.sh. On the **GitHub 仓库** tab, clicking **搜索** or pressing `Enter` sends the query to GitHub. You can sort the results by stars. Open a repository, select the skills you need, and review the source and installation scope before confirming.

![Code review is enabled for two clients. Test reports has no global assignments.](screenshots/library.png)

Checked icons next to **代码审查** (Code review) indicate global assignments. Click a client icon to toggle its assignment.

### Enable a skill for one project

To assign **测试报告** (Test reports) to a single repository, leave the global assignment icons unchecked.

1. Enter the local repository path under **资源库 → 项目 → 添加项目**.
2. Return to the skill list. On the **测试报告** row, click the assignment button just left of the ellipsis. Select the repository under **项目分配**.
3. Check the clients that need the skill and click **应用到项目** (Apply to project).

To revoke an assignment, clear the boxes and apply again. For supported clients, exclude a project from a global skill with **项目内禁用 → 保存例外**.

If skills appear differently across clients, open **… → 技能管理 → 同步与路由 → 查看 Agent 路由** at the top right of the skill list. This view explains which clients use a shared entry, links, or separate copies and what limits each client’s options.

### Check for skill updates

Under **资源库 → 技能**, click **检查更新** and then **开始检查** (Start check) or **重新检查** (Check again). Relayouter contacts your configured GitHub and Git repositories and looks for new skills in linked folders. A manual check does not install updates.

Click **取消** or close the panel to stop the check. If it times out after two minutes, check your connection and the skill sources, then click **重新加载** to retry. If Relayouter cannot verify some versions, select **全部可重取** to see the status of each skill.

### Translate skill and MCP server descriptions

Under **设置 → 模型与路由**, select a **翻译模型** (translation model) or enable **允许自动翻译市场简介** for marketplace descriptions. For installed skills, grant access to the provider that will handle the request under **技能简介翻译授权**. Start the built-in gateway under **网关** before requesting new translations.

Choose **… → 翻译简介** in the skill list, the skill marketplace, or the search results under **添加 MCP 服务**. For marketplace entries, Relayouter sends names and descriptions. For installed skills, it sends only descriptions from the filtered list, excluding skill names and file contents. The model provider may charge for translation. Review the model and text, then click **翻译为中文**. Choose **显示原文** in the same menu to switch back.

## Assign MCP servers

Open **资源库 → MCP 服务** and click **添加服务**. Enter the connection details from the server’s instructions or import an existing server with **发现本机资源**. Select a client. For clients that support project settings, you can also choose a project in the assignment panel.

Choose **导入 JSON** to parse existing configuration locally. Check the source and connection details first, as the configuration may contain secrets or executable commands. For multiple servers, review and confirm each one separately and choose who can use it. Tool permissions and client assignments in the JSON are ignored.

![MCP servers with filters and controls for assignment, editing, and project settings](screenshots/library-mcp.png)

For a local command, **启动参数** passes arguments in list order. Add a path containing spaces as a single argument. Empty arguments are preserved. Bulk input shows plain text, so enter arguments containing secrets individually. When changing the address or connection method, review which credentials will be reused or removed.

If a synced command fails on this computer, open **本机启动命令** in server details to override the executable, arguments, or environment locally. Select **恢复共享启动配置** and apply to remove the override. **MCP 工具统计** shows calls and failures for this server over the last seven days. Calls that bypass the local Hub may be missing.

For Magpie’s built-in image generation, image recognition, and web search servers, the installation preview and server details show the current model settings. Click a setting to review or change it. After saving and enabling a model, you can also click **分配 MCP 服务** in the model picker. Actual calls may incur charges. A connection check can read the tool list but cannot verify that the model will complete a request.

Open **管理 → 查看 Agent 路由** to see which clients use MCP Hub for global assignments and which require direct connections. In the server’s **工具与参数** panel, click **检查并读取工具**, check **常驻** for individual tools, and save. When Hub lists tools on demand, it always offers enabled, pinned tools to the model.

**管理 → 检查闲置服务** lists servers unused for at least 30 days only when the local Hub can track every call. If a server has no call history, the observation period starts at the first check. Select servers and click **预览禁用** to review affected clients. Disabling keeps settings and assignments, so you can re-enable a server from its details.

If a server is missing, check that the client supports its connection method, then [sync assignments](#sync-and-restore-resources). Reopen the project, call a tool, and check recorded calls under **用量 → 请求 → 筛选 → MCP 工具统计**.

### Read skills through MCP Hub on this computer

The **资料库 API** (Library API) permission also allows writes to instructions and skills. Grant it only to a dedicated key for a trusted client. Select the key under **网关 → 网关密钥** and set **单独授权 → 资料库 API** to **仅本机** (This computer only).

With MCP Hub enabled, local clients such as Kettu’s magpie-gateway plugin can connect directly to the gateway at `/mcp/magpie/hub` with that key and call `get_skill` to read `SKILL.md` and supporting files. The key’s MCP, model, account, and budget restrictions still apply. Memory access requires separate permission.

## Include memories in instructions or convert them to skills

Choose which clients receive instructions under **资源库 → 指令集 → 编辑共享指令**. Enable **写入 Agent 指令** under **记忆 → 指令摘要** to include relevant memories in those clients’ instruction files. Turning off **在摘要中包含原因** removes reasons from the summary while preserving them in each memory.

Open an active **流程** (procedure) memory and click **转为技能** to preview global assignments. The skill goes to clients that receive instructions and support skills. If none qualify, it goes to all clients that support skills. Other projects can use the skill too. Review the scope, then click **创建技能并归档** to write the procedure and its reason to `SKILL.md` and archive the original memory.

## Sync and restore resources

Click **同步分配** in **资源库**, or select **查看并同步** when Relayouter detects local changes.

**Sync covers the entire library**, including resources outside the current filter. Review file and worktree changes before clicking **同步**. If files changed after the preview, click **重新检查**. You can pause background sync under **设置 → 通用 → 资源库后台同步**.

Recover deleted skills and servers under **资源库 → 回收站**. Conversations have their own trash. In either view, check individual items, hold `Shift` to select a range, or press `Ctrl+A` to select all current results. Changing the filter clears the selection.

Click **恢复所选** and review the list. For resources, choose whether to restore project assignments and project exclusions. If a resource or file with the same name already exists, the conflicting item stays in the trash. **永久删除** cannot be undone. Review your selection before confirming. Recover archived memories under **记忆 → 已归档**.

Removing a project from the list leaves its files and configuration in place. To remove assignments as well, clear them in the project before removing it.

## Import a project configuration

A project file can include hook commands, subagent definitions, plugins, Pi packages, and instructions. Only merge content from sources you trust.

1. Open the target project under **资源库**. Choose **项目配置迁移 → 选择文件导入** and select a Magpie project JSON file.
2. Check the destination and resource assignments. Click **确认合并**. If any additions require review, Relayouter lists them before writing changes. Review them and click **信任并合并** (Trust and merge) to proceed.
3. Check the results for missing resources. The project keeps its existing instructions and assignments.

## Install and update plugins from the marketplace

Opening **插件 → 插件市场** (Plugin marketplace) fetches the catalog online. Typing filters the current list locally. With at least two characters in the search field, pressing `Enter` or clicking **搜索 npm** sends your query to npm.

1. Under **发现** (Discover) or **GitHub**, filter by category and installation status. Click **默认排序** to sort by name (**按名称**) or show installed plugins first (**已安装优先**). Plugins without an available logo use their category icon.
2. Open a plugin’s details to check its source, publisher, and version. Click **查看插件说明** to read the author’s instructions. A plugin can run native code outside the page sandbox. If you trust the source, click **安装插件…** and confirm.
3. After installation, the details page shows the actions available for that plugin. For example, you can open a plugin page directly or click **查看工具与分配** to assign a plugin’s MCP server to clients. Click **返回市场** to return to your search results.

Under **插件 → 已安装**, click **详情 → 编辑插件选项** to edit switches, numbers, text, and lists of strings. If the plugin includes an example, use **填入插件示例** to start an empty configuration or **补充示例字段** to add missing fields while keeping existing values. Use **高级 JSON** for more complex options. The source may contain secrets, so avoid revealing it while sharing your screen. Click **还原** to undo edits. Changes take effect when you click **保存**.

Some provider plugins offer separate switches. Open **供应商插件选项** from the installed plugin’s details or its provider page. Read the plugin’s description and any confirmation prompt before changing a switch.

Open **插件市场 → 检查更新** to compare versions. If multiple plugins have updates, click **批量更新…**. Disabled and pinned plugins start unchecked. Updating a pinned npm package removes its version pin. Review your selection, click **更新所选**, then check the results for any failures and their causes.

## Review plugin permissions

Relayouter disables third-party plugins imported from Magpie and their automatic updates by default. In **插件**, press `Ctrl+F` to search for a plugin, page, or panel. Find the plugin in **权限与恢复** and click **管理** to review page access, external links, and automatic updates.

Choose **离线检查** in plugin details, or scan all installed plugins under **权限与恢复**. The scan reads local packages without running plugins or connecting to the network. A clean result cannot guarantee that a plugin is safe.

If multiple plugins register the same provider, review **供应商冲突** in plugin details. Without a current load record, use **检查运行状态**, which may start the plugin host. The selected plugin will handle logins and requests for that provider. Verify that you trust it before clicking **切换并重启宿主**. This restarts the shared Bun host. The previous host can remain active for up to ten minutes to finish existing calls.

Page permissions cover only the local read APIs and external links available to pages and panels. Plugin hosts and local services can still access the network. To stop a local service or Bun hook, disable the entire plugin.

If a plugin page says its local service needs Bun, click **下载 Bun 并打开** to download the runtime over the network and reopen the page. If you already have Bun, you can set the `MAGPIE_BUN` environment variable to the full path to `bun.exe`, restart Relayouter, and open the page again. If you started the plugin’s service separately on this computer, click **服务已启动，直接打开** to skip the download.

With at least two enabled standalone pages, open **页面与面板 → 页面排序**. Use **上移** or **下移** to reorder pages, then save. The list includes pages outside the search results. Attached panels have no separate position.

![An active usage plugin with a shortcut back to the built-in view](screenshots/plugins.png)

Web plugins load WebView2 on demand. If a plugin replaces the usage page, click **原生用量** under its name to return to the built-in view. The **资源库** switch controls the library entry. **模型路由组** controls the routing groups entry.
