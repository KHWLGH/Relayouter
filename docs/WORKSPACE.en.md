[← User guide](README.en.md) · [简体中文](WORKSPACE.md)

# Library, artifacts, and plugins

**资源库** (Library) holds skills, instructions, and tools for your clients. **作品** (Artifacts) stores pages and their versions. **插件** (Plugins) add pages, panels, and background features to Relayouter itself.

## Assign skills to a project

Open **资源库 → 技能** (Skills). Click **安装技能** to add a skill or **发现本机资源** to import existing files.

![Code review is enabled for two clients. Test reports has no global assignments.](screenshots/library.png)

The two checked icons next to **代码审查** (Code review) mean those clients can use it in every project. Click a client icon to toggle this global setting.

### Enable a skill for one project

In the screenshot, **测试报告** (Test reports) has no global assignments. Leave those icons unchecked to enable the skill for a single repository.

1. Choose the repository folder in **资源库 → 项目 → 添加项目**.
2. Return to the skill list. On the **测试报告** row, click the assignment button just left of the ellipsis. Select the repository under **项目分配**.
3. Check the clients that need the skill and click **应用到项目** (Apply to project).

To undo the assignment, clear the boxes and apply again. To exclude one project from a global skill, use **项目内禁用** in that project.

## Assign MCP servers

Open **资源库 → MCP 服务** and click **添加服务**. Enter the connection details from the server’s instructions or import an existing server with **发现本机资源**. Select a client. For clients that support project settings, you can also choose a project in the assignment panel.

![MCP servers with filters and controls for assignment, editing, and project settings](screenshots/library-mcp.png)

If the server is missing in the client, check whether the client supports its connection method. Click **同步分配**, review the target files, and confirm. Reopen the project and call a tool. Look for it under **用量 → 请求 → 筛选 → MCP 工具统计**.

## Sync and restore resources

After editing a file elsewhere, open **资源库 → 查看并同步** to compare the local file with the proposed changes. Click **重新检查** if the file changed after the preview. You can pause background sync under **设置 → 通用**.

Recover deleted skills and servers under **资源库 → 回收站**. Select the resources and assignments, resolve any filename conflicts, and confirm. Restore memories from **记忆 → 已归档**. Conversations have their own trash.

Removing a project from the list leaves its files and configuration in place. To remove assignments as well, clear them in the project before removing it.

## Share an artifact

Find a page under **作品**. Click a version to preview it. **打开** at the top right always opens the latest version.

![An artifact with three versions and controls to open or share it](screenshots/works.png)

1. Review the latest version in **版本历史** before sharing it.
2. Click **分享**, pick a server, and choose **发布最新版本**. To keep an existing link, find the page under **已分享** and choose **分享 → 更新分享**.
3. Set the audience under **管理访问权限**. Selecting **撤下分享** revokes the link.

## Review plugin permissions

Imported third-party plugins and their automatic updates are disabled by default. Under **插件**, press `Ctrl+F` to search by plugin, page, or panel. Open **权限与恢复**, find the plugin, and choose **管理**. You can grant each permission separately, including access to usage data and provider lists, opening links in a browser, and automatic updates.

**页面与面板** keeps the page order from Magpie. Once two or more enabled plugins have pages, open **页面排序**, use **上移** and **下移** to reorder them, and click **保存**. This list includes all enabled pages, even those outside your search results. Attached panels follow their plugins.

![An active usage plugin with a shortcut back to the built-in view](screenshots/plugins.png)

Web plugins load WebView2 on demand. To stop a local service or Bun hook, disable the entire plugin.

If a plugin replaces the usage page, click **原生用量** under its name to return to the built-in view. The **资源库与作品** switch controls both the library and artifacts. **模型路由组** controls the routing groups entry.
