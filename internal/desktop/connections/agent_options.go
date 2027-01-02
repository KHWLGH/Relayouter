package connections

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var agentFieldNames = map[string]string{
	"model": "主模型", "effort": "推理强度", "reasoning_effort": "推理强度",
	"subagent": "子 Agent 默认模型", "subagent_model": "子 Agent 路由模型", "subagent_effort": "子 Agent 推理强度",
	"compact_model": "压缩模型", "advisor": "顾问模型", "small": "轻量模型", "memories": "记忆模型",
	"login": "登录方式", "scope": "应用范围", "statusline": "终端状态栏",
	"opus": "Opus 模型", "sonnet": "Sonnet 模型", "haiku": "Haiku 模型",
	"opus_effort": "Opus 推理强度", "sonnet_effort": "Sonnet 推理强度", "haiku_effort": "Haiku 推理强度",
	"fable": "Fable 模型", "fable_effort": "Fable 推理强度",
	"auto_mode": "自动模式判定模型", "permission_mode": "权限模式", "ultracode": "Ultracode",
	"protocol": "请求协议", "provider": "服务来源", "account": "使用账号", "action_check": "操作检查",
	"fasttools": "快速工具", "subagent_pool": "子 Agent 模型池", "advisor_interval": "顾问调用间隔",
	"advisor_review": "顾问审核", "planner": "规划模型", "harness": "运行环境", "codex_as_tui": "使用 Codex TUI",
	"fast": "快速模型", "standard": "标准模型", "deep": "深度模型", "visual": "视觉模型", "image": "图像模型",
}

var agentValueNames = map[string]map[string]string{
	"codex/scope":            {"": "整个 Codex", "profile": "仅 codex -p magpie"},
	"codex/login":            {"switch": "ChatGPT 额度用尽后切至网关", "api": "网关 API", "gateway": "始终使用网关"},
	"codex/statusline":       {"on": "显示额度"},
	"claude/statusline":      {"on": "显示额度"},
	"claude/login":           {"": "网关密钥", "claudeai": "保留 claude.ai 登录"},
	"claude/permission_mode": {"default": "默认", "acceptEdits": "允许编辑", "plan": "计划模式", "auto": "自动", "dontAsk": "拒绝未授权操作", "bypassPermissions": "跳过权限确认"},
	"claude/ultracode":       {"on": "开启"},
	"opencode/protocol":      {"": "随模型选择"},
}

func agentOptionNames(kind string, f agent.Field) map[string]string {
	if f.Setting != nil {
		if f.Setting.Type == "toggle" {
			return map[string]string{"true": "开启", "false": "关闭"}
		}
		names := make(map[string]string)
		for _, option := range f.Setting.Options {
			names[option.Value] = pluginText(option.Labels, option.Label)
		}
		return names
	}
	if isEffort(f.Key) {
		return effortNames
	}
	return agentValueNames[kind+"/"+f.Key]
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
	"claude/fable": "跟随主模型", "claude/fable_effort": "跟随会话", "claude/permission_mode": "使用内置设置",
	"claude/subagent": "跟随主模型", "claude/advisor": "默认", "claude/auto_mode": "默认", "claude/ultracode": "关闭",
}

var effortNames = map[string]string{
	"auto": "自动", "off": "已关闭", "none": "无", "minimal": "最低", "low": "低",
	"medium": "中", "high": "高", "xhigh": "极高", "max": "最高", "persistent": "持续",
}

var effortOrder = []string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "persistent"}

// Keep unrecognised choices, including "auto" and the default, at their
// original positions. The catalog can share its options across Agents.
func orderedEfforts(picks []agent.Option) []agent.Option {
	out := slices.Clone(picks)
	for i, pick := range out {
		rank := slices.Index(effortOrder, pick.Value)
		if rank < 0 {
			continue
		}
		at := i
		for j := i - 1; j >= 0; j-- {
			before := slices.Index(effortOrder, out[j].Value)
			if before < 0 {
				continue
			}
			if before <= rank {
				break
			}
			out[at] = out[j]
			at = j
		}
		out[at] = pick
	}
	return out
}

// Both the picker and its stale-write check must see the same set.
func agentPicks(a *agent.Agent, f agent.Field, cur map[string]string) []agent.Option {
	picks := a.Picks(f, cur)
	if isEffort(f.Key) {
		picks = orderedEfforts(picks)
	}
	key := a.ListsFor() + "/" + f.Key
	reset := agentDefaults[key]
	if f.Own && f.Setting != nil && f.Setting.Type != "text" {
		reset = "默认"
	}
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

func agentGroup(o *agent.Option) bool {
	return o.Group == agent.RoutingGroups || strings.HasPrefix(o.Ref, provider.GroupPrefix) || strings.HasPrefix(o.Ref, provider.AutoPrefix)
}

// Display labels commonly spell a catalog reference as "Provider / Model".
func agentModelShowsRef(label, ref string) bool {
	if group, model, ok := strings.Cut(label, " / "); ok {
		label = strings.TrimSpace(group) + "/" + strings.TrimSpace(model)
	}
	return strings.EqualFold(label, ref)
}

// Ref is the catalog ID. An agent's Value may have its own prefix or
// be a display name with no provider ID at all.
func (d *Manager) agentModelIcon(o *agent.Option) (id, icon string) {
	if agentGroup(o) {
		return "", ""
	}
	id, _, _ = strings.Cut(o.Ref, "/")
	if id == "" && !o.Via {
		id = strings.ToLower(o.Direct)
	}
	icon = d.ProviderIcons[id]
	if icon == "" && d.Providers.Data != nil {
		icon = d.Providers.Data.Sources[id].Icon
	}
	if icon == "" || icon == "generic" {
		icon = widgets.Fallback(o.GroupIcon, o.Icon)
	}
	return id, icon
}

func (d *Manager) agentModelBrand(c *ui.Context, o *agent.Option, size float32) {
	if o != nil {
		if agentGroup(o) {
			widgets.Icon(c, "路由组", size, widgets.Body)
			return
		}
		if id, icon := d.agentModelIcon(o); id != "" || icon != "" {
			widgets.Brand(c, id, icon, size)
			return
		}
	}
	widgets.Icon(c, "model", size, widgets.Body)
}

func (d *Manager) agentModelSelect(c *ui.Context, a AgentInfo, f widgets.Item) ui.Element {
	// BindAgent refreshes the rows and checks cursor identity on each
	// catalog replacement. Keep an open search through a tier change.
	key := struct{ agent, path, list, field, value string }{a.ID, a.path, a.listID, f.ID, f.Note}
	option := a.selectedOption(f)
	title := widgets.Fallback(widgets.NameOf(a.Choices[f.ID], f.Note), widgets.Fallback(f.Note, "默认"))
	tip := i18n.T(f.Name) + "\n" + title
	if option != nil && option.Ref != "" {
		tip += "\n" + option.Ref
	} else if option == nil && f.Note != "" {
		tip += "\n" + i18n.T("当前模型不在列表中")
	}
	b := widgets.RawTip(c, ui.ButtonBase(c.Key(key)).Label(i18n.T(f.Name)).Cursor(ui.CursorPointer).Height(30).PaddingX(7).Gap(5).Radius(widgets.Tokens.Sizes.CornerRadius), tip)
	p := ui.Local(b, "model-picker", func() AgentPicker { return AgentPicker{} })
	b.OnClick(func() {
		if p.Open {
			p.Open = false
			return
		}
		*p = AgentPicker{ModelPicker: widgets.ModelPicker{Open: true, Focus: true}}
	})
	b.Background(widgets.Soft)
	if b.Hovered() || p.Open {
		b.Background(widgets.Shade)
	}
	b.Children(func() {
		d.agentModelBrand(c, option, 18)
		widgets.Flex(widgets.Label(c, title, 13, widgets.Ink)).TruncateMiddle()
		ui.Icon(c, widgets.DownIcon).Size(13, 13).Shrink(0).TextColor(widgets.Body)
	})
	if p.Open {
		p.Popup(c, b, d.modelView(p, a, f, false), nil)
	}
	return b
}

// The plain picker does not rebind, so retire its cached options and
// cursor whenever a different catalog is published.
type agentPickerKey struct {
	name    string
	catalog *AgentCatalog
}

func (d *Manager) agentSelect(c *ui.Context, name, current string, options []widgets.NamedValue, o *agent.Option, choose func(string)) ui.Element {
	key := agentPickerKey{name, d.Agents.Data}
	title := widgets.Fallback(widgets.NameOf(options, current), "默认")
	tip := name + "\n" + title
	if current != "" && agentRouteKind(o) != "" {
		tip += "\n" + agentRoute(current, o)
	}
	b := widgets.Tip(c, ui.ButtonBase(c.Key(key)).Label(i18n.T(name)).Cursor(ui.CursorPointer).Height(30).PaddingX(7).Gap(5).Radius(widgets.Tokens.Sizes.CornerRadius), tip)
	p := ui.Local(b, "picker", func() widgets.UsagePicker { return widgets.UsagePicker{} })
	b.OnClick(func() {
		if p.Open {
			p.Open = false
			return
		}
		items := make([]widgets.Item, len(options))
		for i, item := range options {
			items[i] = widgets.Item{ID: item.Value, Name: item.Name}
		}
		*p = widgets.UsagePicker{Open: true, Focus: true, Options: items, Visible: slices.Clone(items)}
	})
	b.Background(widgets.Soft)
	if b.Hovered() || p.Open {
		b.Background(widgets.Shade)
	}
	b.Children(func() {
		hasBrand := o != nil && (o.Ref != "" || o.Direct != "" || o.Icon != "" || o.GroupIcon != "")
		if hasBrand || strings.Contains(name, "模型") {
			d.agentModelBrand(c, o, 18)
		}
		widgets.Flex(widgets.Label(c, title, 13, widgets.Ink)).TruncateMiddle()
		ui.Icon(c, widgets.DownIcon).Size(13, 13).Shrink(0).TextColor(widgets.Body)
	})
	if p.Open {
		p.Popup(c, b, name, current, false, true, func(value string) {
			if d.Agents.Data == key.catalog && !d.Agents.Busy && !d.Saving {
				choose(value)
			}
		})
	}
	return b
}
