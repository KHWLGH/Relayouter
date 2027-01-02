# 0.4.0 - 2027-01-03

**English** | [简体中文](zh-CN.md)

Relayouter 0.4.0 removes Artifacts (作品), its MCP server, and page sync. Your files stay on this computer and published links remain active. To stop sharing, revoke the links in the previous version before upgrading.

## Choose provider models

- Relayouter automatically saves selections in 供应商 → 可用模型 (Providers → Available models). It groups rapid changes together, so you can switch providers immediately. When you quit normally, the app waits for pending saves to finish.
- If a save fails, Relayouter keeps your changes. Check 未保存 (Unsaved) for details and retry. 客户端未同步 (Client selections not synced) means the provider changes were saved. Retrying adds only the missing models to linked client lists.
- If refreshing a standard API provider would disable models or change your selection policy, review the changes in 模型列表变更 (Model list changes) before applying them.

## Usage and conversations

- Relayouter batches refreshes during sustained traffic. If new gateway requests are independent of earlier ones, Relayouter can update totals without recalculating the entire log.
- The 5-second and 10-second options control how often Relayouter checks for changes. During sustained traffic, usage refreshes about every 30 seconds. Press F5 in 用量 → 概览 (Usage → Overview) to refresh usage and account quotas immediately.
- Fixed missing usage in Claude Code sessions that use spaces or tabs in the record format. Historical totals may increase when Relayouter rebuilds the index. The original session files stay unchanged.

## Gateway and skills

- Updated the built-in gateway to Magpie v0.1.8292. Relayouter continues to omit upstream product analytics and promotional requests.
- Fixed a problem that prevented you from closing the skill update panel when a check stalled. Click 取消 (Cancel) or close the panel to stop a check. Checks time out after two minutes.
- Restored get_skill in the local MCP Hub. With the hub enabled, local clients such as Kettu’s magpie-gateway plugin can read skills and supporting files within the permissions of their gateway key.
