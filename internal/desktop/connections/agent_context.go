package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type agentPreferences struct {
	windows      map[string]int
	compact      settings.AgentCompact
	own          bool
	percent      int
	async        bool
	asyncPercent int
	held         string
}

func readAgentPreferences(s *settings.Settings, kind string) agentPreferences {
	p := agentPreferences{windows: s.AgentContexts[kind], percent: s.CompactPercent(kind)}
	p.compact, p.own = s.AgentCompacts[kind]
	if !p.own && slices.Contains(settings.CompactAgents, kind) {
		inherited := s.ForAgent(kind)
		p.compact = settings.AgentCompact{At: inherited.CompactAt, Full: inherited.FullContext, Default: inherited.DefaultWindow || s.GrokOwnCompact() && kind == "grok"}
	}
	if kind == "codex" {
		p.async, p.asyncPercent = s.CodexAsyncCompact, s.CodexAsyncCompactPercent
	}
	return p
}

func agentTokens(value string) (int, error) {
	n, err := provider.ParseTokens(value)
	if err != nil || n <= 0 {
		return 0, errors.New("请填写正数，例如 128000、256K 或 1.5M")
	}
	return n, nil
}

func agentPercent(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(value, "%")))
	if err != nil || n < 1 || n > 100 {
		return 0, errors.New("请填写 1 到 100 的整数，留空恢复默认值")
	}
	return n, nil
}

func percentText(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + "%"
}

func (p agentPreferences) mode() string {
	switch {
	case !p.own:
		return ""
	case !p.compact.Full:
		return "at"
	case p.compact.Default:
		return "default"
	default:
		return "full"
	}
}

func (p agentPreferences) compactText() string {
	text := "完整窗口"
	if !p.compact.Full {
		size := widgets.Fallback(widgets.ContextWindow(p.compact.At), widgets.ContextWindow(settings.WorkingWindow))
		text = size + " 时压缩"
	} else if p.compact.Default {
		text = "模型默认窗口"
	}
	if !p.own {
		text = "跟随全局（" + text + "）"
	}
	return text
}

func agentLink(c *ui.Context, name, value string, open func()) {
	widgets.Tip(c, widgets.Action(c, name, open).FillWidth().Height(38).Gap(8), name+"\n"+value).Children(func() {
		widgets.Label(c, name, 14, widgets.Ink).MaxWidthPercent(40)
		widgets.Flex(widgets.Label(c, value, 13, widgets.Body)).TextAlign(ui.End).TruncateMiddle()
		widgets.Icon(c, "next", 15, widgets.Body)
	})
	widgets.Rule(c)
}

func (d *Manager) agentContext(c *ui.Context, a AgentInfo) {
	p, kind := a.preferences, a.listID
	if a.ID != kind && kind != "" {
		widgets.Label(c, "窗口和压缩设置与 "+kind+" 共用", 13, widgets.Body).MarginTop(8)
	}
	if _, o := a.configuredModel(); o != nil && o.Context > 0 {
		widgets.KeyValue(c, "当前模型目录窗口", widgets.ContextWindow(o.Context))
	}
	size := widgets.Fallback(widgets.ContextWindow(p.windows["*"]), "沿用各模型窗口")
	count := len(p.windows)
	if p.windows["*"] > 0 {
		count--
	}
	if count > 0 {
		size += fmt.Sprintf("（%d 个例外）", count)
	}
	if len(a.Fields) > 0 || a.listsModels || len(p.windows) != 0 {
		agentLink(c, "上下文窗口", size, func() { d.editAgentWindows(a) })
	} else {
		widgets.KeyValue(c, "上下文窗口", "在 Agent 内设置")
	}
	if slices.Contains(settings.CompactAgents, kind) {
		agentLink(c, "长对话压缩", p.compactText(), func() { d.editAgentCompact(a) })
	}
	if slices.Contains(settings.CompactPctAgents, kind) {
		pct := percentText(p.percent)
		agentLink(c, "压缩触发比例", widgets.Fallback(pct, "Agent 默认"), func() {
			d.Host.EditText(a.Name+" 的压缩触发比例", "窗口百分比（1–100，留空恢复默认）", pct, false, func(v string) error {
				n, err := agentPercent(v)
				if err != nil {
					return err
				}
				s, err := settings.RefChecked()
				if err != nil {
					return err
				}
				if s.CompactPercent(kind) != p.percent {
					return core.ErrChanged
				}
				return provider.SetAgentCompactPct(kind, n)
			})
		})
	}
	if kind == "codex" {
		label := "关闭"
		if p.async {
			label = widgets.Fallback(percentText(p.asyncPercent), "开启（默认 65%）")
		}
		agentLink(c, "后台压缩", label, func() { d.editAgentAsync(a) })
		if p.held != "" {
			widgets.Paragraph(c, "Codex 优先读取 config.toml 中的 "+p.held)
		}
	}
	if f, ok := a.QuickField("compact_model"); ok {
		d.agentFields(c, a, []widgets.Item{f}, d.DetailWidth())
	}
	if d.Agents.Data != nil {
		d.agentTools(c, a)
	}
}

type agentWindows struct {
	kind     string
	original map[string]int
	values   map[string]string
	ids      []string
	models   []widgets.NamedValue
}

func newAgentWindows(a AgentInfo, entries []provider.Entry) *agentWindows {
	source := a.preferences.windows
	e := &agentWindows{kind: a.listID, original: source, values: map[string]string{}}
	for id, size := range source {
		e.values[id] = widgets.ContextWindow(size)
		if id != "*" {
			e.ids = append(e.ids, id)
		}
	}
	slices.Sort(e.ids)
	for _, entry := range entries {
		e.models = append(e.models, widgets.NamedValue{Value: entry.ID, Name: entry.ID})
	}
	return e
}

func (d *Manager) editAgentWindows(a AgentInfo) {
	title := a.Name + " 的上下文窗口"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if err := provider.FileError(); err != nil {
			return nil, err
		}
		if _, err := settings.RefChecked(); err != nil {
			return nil, err
		}
		e := newAgentWindows(a, provider.ShownFor(a.listID))
		return &core.Sheet{Title: title, Body: e.view, Apply: e.save}, ctx.Err()
	})
}

var windowPresets = widgets.Values([]string{"128K", "200K", "256K", "400K", "512K", "1M"})

func (e *agentWindows) view(c *ui.Context) {
	widgets.Label(c, "通用上限只缩短已知窗口。单独设置的模型优先。", 13, widgets.Body).MarginBottom(8)
	line := func(id, name string) {
		widgets.Row(c.Key(id), 42).Gap(6).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)), name)
			value := e.values[id]
			widgets.SearchField(c, "窗口大小 "+id, &value, "如 300K").Label(i18n.T("窗口大小") + " " + id).Width(86).OnChange(func() { e.values[id] = value })
			widgets.PickValue(c, "常用窗口 "+id, "上下文", "常用", value, windowPresets, func(v string) { e.values[id] = v }).Width(72)
			widgets.Quick(c, "close", "移除窗口 "+id, func() {
				delete(e.values, id)
				e.ids = slices.DeleteFunc(e.ids, func(key string) bool { return key == id })
			}).Disabled(id == "*" && value == "")
		})
		widgets.Rule(c)
	}
	line("*", "全部模型（留空沿用原窗口）")
	for _, id := range e.ids {
		line(id, id)
	}
	if len(e.models) > 0 {
		widgets.PickModel(c, "单独设置模型", "plus", "单独设置模型", "", e.models, func(id string) {
			if _, found := e.values[id]; !found && id != "" {
				e.ids = append(e.ids, id)
				e.values[id] = e.values["*"]
			}
		}).FillWidth().MarginTop(12)
	}
}

func (e *agentWindows) save(ctx context.Context) (string, error) {
	next := make(map[string]int)
	for id, v := range e.values {
		if id == "*" && strings.TrimSpace(v) == "" {
			continue
		}
		n, err := agentTokens(v)
		if err != nil {
			return "", fmt.Errorf("%s 的窗口大小无效，%w", id, err)
		}
		next[id] = n
	}
	s, err := settings.RefChecked()
	if err != nil {
		return "", err
	}
	if !maps.Equal(s.AgentContexts[e.kind], e.original) {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", provider.SetAgentContexts(e.kind, next)
}

func (d *Manager) editAgentCompact(a AgentInfo) {
	p := a.preferences
	mode, at := p.mode(), widgets.ContextWindow(p.compact.At)
	choices := []widgets.NamedValue{{Value: "", Name: "跟随全局"}, {Value: "at", Name: "指定阈值"}, {Value: "default", Name: "模型默认窗口"}, {Value: "full", Name: "完整窗口"}}
	d.Host.PromptSheet(&core.Sheet{Title: a.Name + " 的长对话压缩", Body: func(c *ui.Context) {
		widgets.NamedChoice(c, "压缩方式", &mode, choices)
		if mode == "at" {
			widgets.Input(c, "压缩阈值（Token）", widgets.ContextWindow(settings.WorkingWindow), &at)
		}
		widgets.Paragraph(c, "对网关模型生效。模型或供应商单独设置的压缩阈值优先。")
	}, Apply: func(ctx context.Context) (string, error) {
		var compact *settings.AgentCompact
		if mode != "" {
			v := p.compact
			v.Full, v.Default = mode != "at", mode == "default"
			if mode == "at" {
				v.At = 0
				if strings.TrimSpace(at) != "" {
					n, err := agentTokens(at)
					if err != nil {
						return "", err
					}
					v.At = n
				}
			}
			compact = &v
		}
		s, err := settings.RefChecked()
		if err != nil {
			return "", err
		}
		if now := readAgentPreferences(s, a.listID); now.own != p.own || now.compact != p.compact {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", provider.SetAgentCompact(a.listID, compact)
	}})
}

func (d *Manager) editAgentAsync(a AgentInfo) {
	p := a.preferences
	on, pct := p.async, percentText(p.asyncPercent)
	d.Host.PromptSheet(&core.Sheet{Title: a.Name + " 的后台压缩", Body: func(c *ui.Context) {
		widgets.SheetSwitch(c, "启用后台压缩", on, false, func(v bool) { on = v })
		widgets.Rule(c)
		if on {
			widgets.Input(c, "窗口百分比（1–100，留空恢复默认）", "65%", &pct)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		n := p.asyncPercent
		if on {
			var err error
			n, err = agentPercent(pct)
			if err != nil {
				return "", err
			}
		}
		s, err := settings.RefChecked()
		if err != nil {
			return "", err
		}
		if s.CodexAsyncCompact != p.async || s.CodexAsyncCompactPercent != p.asyncPercent {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", provider.SetCodexAsyncCompact(on, n)
	}})
}
