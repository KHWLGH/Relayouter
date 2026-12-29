package connections

import (
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

var agentFieldNames = map[string]string{
	"model": "主模型", "effort": "推理强度", "reasoning_effort": "推理强度",
	"subagent": "子 Agent 默认模型", "subagent_model": "子 Agent 路由模型", "subagent_effort": "子 Agent 推理强度",
	"compact_model": "压缩模型", "advisor": "顾问模型", "small": "轻量模型", "memories": "记忆模型",
	"login": "登录方式", "scope": "应用范围", "statusline": "终端状态栏",
	"opus": "Opus 模型", "sonnet": "Sonnet 模型", "haiku": "Haiku 模型",
	"opus_effort": "Opus 推理强度", "sonnet_effort": "Sonnet 推理强度", "haiku_effort": "Haiku 推理强度",
	"auto_mode": "自动模式判定模型", "permission_mode": "权限模式", "ultracode": "Ultracode",
}

var agentValueNames = map[string]map[string]string{
	"codex/scope":       {"": "整个 Codex", "profile": "仅 codex -p magpie"},
	"codex/login":       {"switch": "ChatGPT 额度用尽后切至网关", "api": "Magpie API", "gateway": "始终使用 Magpie 网关"},
	"codex/statusline":  {"on": "显示额度"},
	"claude/statusline": {"on": "显示额度"},
	"claude/ultracode":  {"on": "开启"},
}

// Picks lists concrete models and efforts. These built-in fields also
// accept an empty value to clear an override. Other fields may disconnect
// the Agent on an empty value, so only add documented reset choices.
var agentDefaults = map[string]string{
	"codex/effort": "默认", "codex/subagent_effort": "默认", "codex/statusline": "关闭",
	"codex/subagent": "由主 Agent 决定", "codex/subagent_model": "按请求选择",
	"codex/compact_model": "默认", "codex/memories": "默认",
	"claude/effort": "默认", "claude/subagent_effort": "跟随会话", "claude/statusline": "关闭",
	"claude/opus_effort": "跟随会话", "claude/sonnet_effort": "跟随会话", "claude/haiku_effort": "跟随会话",
	"claude/opus": "跟随主模型", "claude/sonnet": "跟随主模型", "claude/haiku": "跟随主模型",
	"claude/subagent": "跟随主模型", "claude/advisor": "默认", "claude/auto_mode": "默认", "claude/ultracode": "关闭",
}

// Both the picker and its stale-write check must see the same set.
func agentPicks(a *agent.Agent, f agent.Field, cur map[string]string) []agent.Option {
	picks := a.Picks(f, cur)
	key := a.ListsFor() + "/" + f.Key
	reset := agentDefaults[key]
	if reset == "" || f.Options == nil {
		return picks
	}
	addLead := key == "codex/subagent_model"
	if len(picks) == 0 && !addLead && cur[f.Key] == "" {
		return picks
	}
	addReset := true
	for i := range picks {
		switch picks[i].Value {
		case "":
			addReset = false
		case provider.CodexSubagentLead:
			addLead = false
		}
	}
	if !addReset && !addLead {
		return picks
	}
	// The catalog may share the slice across Agents and windows.
	out := make([]agent.Option, 0, len(picks)+2)
	if addReset {
		out = append(out, agent.Option{Label: reset})
	}
	if addLead {
		out = append(out, agent.Option{Value: provider.CodexSubagentLead, Label: "跟随主模型"})
	}
	return append(out, picks...)
}
