[← User guide](README.en.md) · [简体中文](WORKSPACE.md)

# Library, artifacts, and plugins

**资源库** (Library) holds skills, instructions, and tools for your clients. **作品** (Artifacts) stores pages and their versions. **插件** (Plugins) add pages, panels, and background features to Relayouter itself.

## Assign skills to a project

Open **资源库 → 技能** (Skills). Click **安装技能** to add a skill or **发现本机资源** to import existing files.

![Code review is enabled for two clients. Test reports has no global assignments.](screenshots/library.png)

Checked icons next to **代码审查** (Code review) indicate global assignments. Click a client icon to toggle its assignment.

### Enable a skill for one project

To assign **测试报告** (Test reports) to a single repository, leave the global assignment icons unchecked.

1. Enter the local repository path under **资源库 → 项目 → 添加项目**.
2. Return to the skill list. On the **测试报告** row, click the assignment button just left of the ellipsis. Select the repository under **项目分配**.
3. Check the clients that need the skill and click **应用到项目** (Apply to project).

To revoke an assignment, clear the boxes and apply again. For supported clients, exclude a project from a global skill with **项目内禁用 → 保存例外**.

## Assign MCP servers

Open **资源库 → MCP 服务** and click **添加服务**. Enter the connection details from the server’s instructions or import an existing server with **发现本机资源**. Select a client. For clients that support project settings, you can also choose a project in the assignment panel.

![MCP servers with filters and controls for assignment, editing, and project settings](screenshots/library-mcp.png)

If a server is missing, check that the client supports its connection method, then [sync assignments](#sync-and-restore-resources). Reopen the project, call a tool, and check recorded calls under **用量 → 请求 → 筛选 → MCP 工具统计**.

## Sync and restore resources

Click **同步分配** in **资源库**, or select **查看并同步** when Relayouter detects local changes.

**Sync covers the entire library**, including resources outside the current filter. Review file and worktree changes before clicking **同步**. If files changed after the preview, click **重新检查**. You can pause background sync under **设置 → 通用 → 资源库后台同步**.

Recover deleted skills and servers under **资源库 → 回收站**. Select the resources and assignments, resolve any filename conflicts, and confirm. Restore memories from **记忆 → 已归档**. Conversations have their own trash.

Removing a project from the list leaves its files and configuration in place. To remove assignments as well, clear them in the project before removing it.

## Share an artifact

Find a page under **作品**. Click a version to preview it. **打开** at the top right always opens the latest version.

![An artifact with three versions and controls to open or share it](screenshots/works.png)

1. Click **分享**. The destination appears under **在线分享**. For a self-hosted service, enter the address under **分享服务器**.
2. Select **发布最新版本**, review the version and contents, then click **确认上传并发布**. The upload includes the title, summary, page files, attachments, and any database contents used by that version.
3. **Anyone with the link can access a new online share by default.** To restrict access, set the audience and members under **管理访问权限** before distributing the link.

When a newer version exists, select the artifact under **已分享** and choose **分享 → 更新分享** to keep the link and permissions. **撤下分享** revokes the link.

For access on the current network, choose **开启局域网分享**. Anyone on that network with the link can open it. **停止局域网分享** revokes the LAN link.

## Review plugin permissions

Relayouter disables third-party plugins imported from Magpie and their automatic updates by default. In **插件**, press `Ctrl+F` to search for a plugin, page, or panel. Find the plugin in **权限与恢复** and click **管理** to review page access, external links, and automatic updates.

Page permissions cover only the local read APIs and external links available to pages and panels. Plugin hosts and local services can still access the network. To stop a local service or Bun hook, disable the entire plugin.

With at least two enabled standalone pages, open **页面与面板 → 页面排序**. Use **上移** or **下移** to reorder pages, then save. The list includes pages outside the search results. Attached panels have no separate position.

![An active usage plugin with a shortcut back to the built-in view](screenshots/plugins.png)

Web plugins load WebView2 on demand. If a plugin replaces the usage page, click **原生用量** under its name to return to the built-in view. The **资源库与作品** switch controls both the library and artifacts. **模型路由组** controls the routing groups entry.
