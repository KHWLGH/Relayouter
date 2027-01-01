package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type toolEntry struct {
	library.Tool
	listed, enabled, pinned bool
}

type toolPanel struct {
	server        *library.Server
	entries       []*toolEntry
	checked       bool
	count, listed int
	query         string
	edits         map[string]map[string]string
}

// Keep saved permissions and defaults even if a tools/list page was missing
// or the server requires sign-in. A missing tool may still be configured.
func newToolPanel(s *library.Server, health *library.ServerHealth) *toolPanel {
	p := &toolPanel{server: s, checked: health != nil, edits: make(map[string]map[string]string)}
	byName := make(map[string]*toolEntry)
	for _, name := range s.DisabledTools {
		byName[name] = &toolEntry{Tool: library.Tool{Name: name, Takes: tooldefaults.Unknown}}
	}
	for _, name := range slices.Concat(s.ShownTools, slices.Collect(maps.Keys(s.ToolDefaults))) {
		if byName[name] == nil {
			byName[name] = &toolEntry{Tool: library.Tool{Name: name, Takes: tooldefaults.Unknown}, enabled: true}
		}
	}
	if health != nil {
		p.count = health.Tools
		for _, tool := range health.ToolList {
			// Magpie clips excessively long protocol names for display.
			if tool.Name == "" || strings.HasSuffix(tool.Name, "…") && len([]rune(tool.Name)) > 128 {
				continue
			}
			byName[tool.Name] = &toolEntry{Tool: tool, listed: true, enabled: !slices.Contains(s.DisabledTools, tool.Name)}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		byName[name].pinned = slices.Contains(s.ShownTools, name)
		p.entries = append(p.entries, byName[name])
		if byName[name].listed {
			p.listed++
		}
	}
	return p
}

// Keep a disabled tool's preference, as Magpie does. Only enabled tools
// are advertised, and turning one back on restores its previous position.
func (p *toolPanel) pinned() []string {
	names := []string{}
	for _, e := range p.entries {
		if e.pinned {
			names = append(names, e.Name)
		}
	}
	return names
}

// The panel is alphabetical. Magpie can preserve the order in which
// another client originally pinned a tool.
func sameTools(sorted, saved []string) bool {
	return slices.Equal(sorted, saved) || slices.Equal(sorted, slices.Sorted(slices.Values(saved)))
}

func (p *toolPanel) dirty() bool {
	return len(p.edits) != 0 || !sameTools(p.disabled(), p.server.DisabledTools) || !sameTools(p.pinned(), p.server.ShownTools)
}

func (p *toolPanel) disabled() []string {
	off := []string{}
	for _, e := range p.entries {
		if !e.enabled {
			off = append(off, e.Name)
		}
	}
	return off
}

func (p *toolPanel) save(ctx context.Context, lib *ResourceLibrary) (string, error) {
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	s := *p.server
	off := p.disabled()
	pins := p.pinned()
	perms, changedPins := !sameTools(off, s.DisabledTools), !sameTools(pins, s.ShownTools)
	var tool, arg, value string
	changes := 0
	if len(p.edits) > 0 {
		all := tooldefaults.Tools{}
		maps.Copy(all, s.ToolDefaults)
		for name, edited := range p.edits {
			args := map[string]json.RawMessage{}
			maps.Copy(args, all[name])
			for key, v := range edited {
				tool, arg, value = name, key, v
				changes++
				if v == "" {
					delete(args, key)
				} else {
					args[key] = json.RawMessage(v)
				}
			}
			all[name] = args
		}
		s.ToolDefaults = all
	}
	var result *library.Result
	var err error
	switch {
	case changes == 0 && !perms && changedPins:
		result, err = library.ServerShownTools(s.Name, pins)
	case changes == 0 && !perms:
		return "工具设置已是最新", nil
	case changes == 0 && !changedPins:
		result, err = library.ServerTools(s.Name, off)
	case changes == 1 && !perms && !changedPins:
		result, err = library.ServerToolDefault(s.Name, tool, arg, value)
	default:
		// Apply a mixed edit with one sync. An explicit empty slice/map
		// tells SaveServer to clear the last setting.
		if changedPins {
			s.ShownTools = pins
		}
		if perms {
			s.DisabledTools = off
		}
		result, err = library.SaveServer(s.Name, s)
	}
	return changeResult("已保存工具设置", libraryResult(result, err))
}

func (d *Library) serverTools(lib *ResourceLibrary, name string, health *library.ServerHealth) {
	d.Host.Prepare("工具与参数", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		s, err := storedServer(name)
		if err != nil {
			return nil, err
		}
		own := ownMCPInfo(installedMCPID(s))
		var p *toolPanel
		form := &core.Sheet{Back: true, Title: "工具与参数", Success: d.reopenServer(lib, name), Dirty: func() bool { return p.dirty() }}
		refresh := func(result *library.ServerHealth) {
			p = newToolPanel(s, result)
			form.Apply = nil
			if len(p.entries) > 0 {
				form.Apply = func(ctx context.Context) (string, error) { return p.save(ctx, lib) }
			}
		}
		refresh(health)
		form.Body = func(c *ui.Context) {
			if p.checked {
				note := fmt.Sprintf("已连接，提供 %d 个工具", p.count)
				if p.listed < p.count {
					note += fmt.Sprintf("  列出 %d 个", p.listed)
				}
				if kept := len(p.entries) - p.listed; kept > 0 {
					note += fmt.Sprintf("，另有 %d 个历史配置", kept)
				}
				widgets.KeyValue(c, s.Name, note)
				if own.title != "" {
					widgets.KeyValue(c, own.title, own.summary())
					widgets.Paragraph(c, "本次只读取工具列表，未调用模型。")
				}
			} else {
				widgets.Paragraph(c, "检查连接可从 "+s.Name+" 读取工具列表和参数定义。下方列出已保存设置的工具。")
			}
			if !p.checked || len(p.entries) == 0 {
				widgets.Button(c, "检查并读取工具", true, func() { d.checkTools(lib, name, refresh) }).
					Disabled(p.dirty()).MarginBottom(12)
			}
			if len(p.entries) == 0 {
				return
			}
			widgets.SearchField(c, "搜索工具", &p.query, "搜索名称、描述或参数")
			widgets.Paragraph(c, "Hub 按需列出工具时，常驻工具会直接提供给模型。禁用工具后保留常驻选择。")
			var shown []*toolEntry
			for _, e := range p.entries {
				if widgets.Matches(p.query, e.Name, e.Description) || slices.ContainsFunc(e.Takes.Args, func(a tooldefaults.Arg) bool { return widgets.Matches(p.query, a.Name) }) {
					shown = append(shown, e)
				}
			}
			widgets.Row(c, 46).Gap(8).Children(func() {
				widgets.Flex(widgets.Label(c, fmt.Sprintf("显示 %d 项  共禁用 %d 项", len(shown), len(p.disabled())), 13, widgets.Body))
				widgets.Button(c, "启用所示", false, func() {
					for _, e := range shown {
						e.enabled = true
					}
				}).Disabled(len(shown) == 0)
				widgets.Button(c, "禁用所示", false, func() {
					for _, e := range shown {
						e.enabled = false
					}
				}).Disabled(len(shown) == 0)
			})
			widgets.Rule(c)
			if len(shown) == 0 {
				widgets.Empty(c, "暂无匹配的工具")
			}
			for _, e := range shown {
				p.toolRow(c.Key(e.Name), e, func() { d.editToolDefaults(p, e) })
			}
		}
		return form, nil
	})
}

func (p *toolPanel) toolRow(c *ui.Context, e *toolEntry, edit func()) {
	note := widgets.Fallback(e.Description, "查看参数")
	if !e.listed {
		note = "已保存  本次未读取"
	}
	if len(p.edits[e.Name]) > 0 {
		note = "默认值待保存  " + note
	} else if n := len(p.server.ToolDefaults[e.Name]); n > 0 {
		note = i18n.F("%d 项默认值  %s", n, note)
	}
	widgets.Row(c, 60).Gap(10).PaddingRight(widgets.SettingInset).Children(func() {
		widgets.Flex(widgets.Action(c, "参数 "+e.Name, edit)).Height(52).Gap(8).PaddingX(widgets.SettingInset).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
				widgets.RawTip(c, widgets.RawLabel(c, e.Name, 14, widgets.Ink).FontWeight(600), e.Name)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
			widgets.Icon(c, "next", 16, widgets.Body)
		})
		ui.Checkbox(c.Key("pin"), &e.pinned, i18n.T("常驻")).Label(i18n.T("常驻") + " " + e.Name).Disabled(!e.enabled && !e.pinned)
		widgets.Switch(c, &e.enabled).Label(i18n.T("启用") + " " + e.Name)
	})
	widgets.Rule(c)
}

// An empty edit clears a default. The JSON string "" is a distinct value.
func checkToolDefault(e *toolEntry, key, value string) error {
	if key == "" {
		return errors.New("请先选择或填写参数名")
	}
	if value != "" {
		if !json.Valid([]byte(value)) {
			return errors.New("请输入有效的 JSON 值，字符串需要双引号")
		}
		switch e.Takes.Problem(key, json.RawMessage(value)) {
		case tooldefaults.Gone:
			return errors.New("当前工具已没有此参数，可以清除旧默认值")
		case tooldefaults.Wrong:
			return errors.New("默认值与参数类型或允许值不符")
		}
		if _, err := (tooldefaults.Tools{e.Name: {key: json.RawMessage(value)}}).Clean(); err != nil {
			return errors.New("请检查参数名称和默认值长度，默认值最大为 64 KB")
		}
	}
	return nil
}

func (p *toolPanel) setDefault(e *toolEntry, key, value string) error {
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)
	if err := checkToolDefault(e, key, value); err != nil {
		return err
	}
	if value == string(p.server.ToolDefaults[e.Name][key]) {
		delete(p.edits[e.Name], key)
		if len(p.edits[e.Name]) == 0 {
			delete(p.edits, e.Name)
		}
		return nil
	}
	if p.edits[e.Name] == nil {
		p.edits[e.Name] = make(map[string]string)
	}
	p.edits[e.Name][key] = value
	return nil
}

func (d *Library) editToolDefaults(p *toolPanel, e *toolEntry) {
	form := &core.Sheet{Back: true, Title: e.Name}
	form.Body = func(c *ui.Context) {
		args := map[string]tooldefaults.Arg{}
		for key := range p.server.ToolDefaults[e.Name] {
			args[key] = tooldefaults.Arg{Name: key}
		}
		for key := range p.edits[e.Name] {
			args[key] = tooldefaults.Arg{Name: key}
		}
		for _, a := range e.Takes.Args {
			args[a.Name] = a
		}
		if e.Description != "" {
			widgets.RawParagraph(c, e.Description)
		}
		widgets.FormSection(c, "参数默认值", "网关只填入调用方省略的参数。返回工具列表后统一保存。")
		for _, key := range slices.Sorted(maps.Keys(args)) {
			a := args[key]
			note := widgets.Fallback(strings.Join(a.Types, " / "), "JSON")
			if a.Required {
				note += "（必填）"
			}
			if v, ok := p.edits[e.Name][key]; ok {
				if v == "" {
					note += "（待清除）"
				} else {
					note += "（待保存）"
				}
			} else if len(p.server.ToolDefaults[e.Name][key]) > 0 {
				note += "（已设置）"
			}
			widgets.LinkRow(c.Key(key), key, note, func() { d.toolValue(p, e, a, form) })
		}
		if e.Takes.Open {
			widgets.Button(c, "添加自定义参数", false, func() { d.toolValue(p, e, tooldefaults.Arg{}, form) }).MarginTop(12)
		} else if len(args) == 0 {
			widgets.Empty(c, "工具未声明参数")
		}
	}
	d.Host.PromptSheet(form)
}

func (d *Library) toolValue(p *toolPanel, e *toolEntry, a tooldefaults.Arg, previous *core.Sheet) {
	key := a.Name
	value := string(p.server.ToolDefaults[e.Name][key])
	if v, ok := p.edits[e.Name][key]; ok {
		value = v
	}
	draft := newToolValue(a, value)
	form := &core.Sheet{Back: true, Title: "编辑默认值", Submit: "确认修改"}
	form.Dirty = func() bool { return key != a.Name || draft.raw() != value }
	form.Validate = func() string {
		name := strings.TrimSpace(key)
		if a.Name == "" {
			_, pending := p.edits[e.Name][name]
			if len(p.server.ToolDefaults[e.Name][name]) > 0 || pending || slices.ContainsFunc(e.Takes.Args, func(v tooldefaults.Arg) bool { return v.Name == name }) {
				return "参数已存在，请从列表中选择并编辑"
			}
		}
		raw := draft.raw()
		if name != "" && raw == "" && value == "" {
			return "请填写默认值"
		}
		if err := checkToolDefault(e, name, raw); err != nil {
			if draft.kind == "integer" {
				return "请输入符合参数要求的整数"
			}
			if draft.kind == "number" {
				return "请输入符合参数要求的数值"
			}
			return err.Error()
		}
		return ""
	}
	form.Body = func(c *ui.Context) {
		widgets.DetailHeader(c, "MCP 服务", e.Name, widgets.Fallback(a.Name, "自定义参数"), strings.Join(a.Types, " / "))
		if a.Name == "" {
			widgets.Input(c, "参数名", "", &key)
		}
		draft.body(c)
		if len(a.Default) > 0 && draft.reveal {
			widgets.KeyValue(c, "服务默认值", string(a.Default))
		}
	}
	form.SubmitLocal = func() {
		if issue := form.Validate(); issue != "" {
			form.Issue = issue
			return
		}
		if err := p.setDefault(e, key, draft.raw()); err != nil {
			form.Issue = err.Error()
			return
		}
		d.Host.PromptSheet(previous)
	}
	d.Host.PromptSheet(form)
}
