package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func modelScopeSummary(k Caller) string {
	switch {
	case slices.Equal(k.Models, []string{access.NoModels}):
		return "禁止调用模型"
	case len(k.heldModels) != 0:
		// Account grants also appear in the provider picker. Leave the
		// editable rules explicit so removing an account revokes its grants.
		return strings.Join(k.heldModels, "、")
	case len(k.Models) != 0:
		return strings.Join(k.Models, "、")
	case slices.ContainsFunc(k.Accounts, func(v string) bool { return !accountExcluded(v) }):
		return "按指定账号的供应商"
	}
	return "全部模型"
}

func accountExcluded(v string) bool {
	return access.Excluded(v) || strings.HasPrefix(v, access.ExcludeMark+access.GroupMark)
}

func accountScopeSummary(entries []string) string {
	if len(entries) == 0 {
		return "不限制账号"
	}
	excluded := 0
	for _, entry := range entries {
		if accountExcluded(entry) {
			excluded++
		}
	}
	return fmt.Sprintf("指定 %d 项   /   排除 %d 项", len(entries)-excluded, excluded)
}

// Account groups use !@group. Local and remote accounts put the mark
// before the last component (office/codex/!id).
func excludeAccount(id string) string {
	at := strings.LastIndexByte(id, '/') + 1
	return id[:at] + access.ExcludeMark + id[at:]
}

type scopeKind string

const (
	scopeModels   scopeKind = "模型范围"
	scopeAccounts scopeKind = "账号范围"
	scopeMCP      scopeKind = "MCP 工具"
)

func mcpCatalog(ctx context.Context) []widgets.Item {
	var items []widgets.Item
	add := func(name, title string, tools []string) {
		items = append(items, widgets.Item{ID: name, Name: name, Note: widgets.Fallback(title, "服务") + "的全部工具"})
		for _, tool := range tools {
			items = append(items, widgets.Item{ID: name + "/" + tool, Name: tool, Note: name})
		}
	}
	for _, server := range gateway.OwnMCPTools(ctx) {
		add(server.Name, server.Title, server.Tools)
	}
	for _, server := range library.KeyMCPServers() {
		var tools []string
		for _, t := range server.Tools {
			tools = append(tools, t.Name)
		}
		add(server.Name, server.Title, tools)
	}
	return items
}

func scopeCatalog(ctx context.Context, kind scopeKind, reveal bool) ([]widgets.Item, error) {
	if kind == scopeMCP {
		return mcpCatalog(ctx), ctx.Err()
	}
	accounts := kind == scopeAccounts
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	defer provider.Hold()()
	var items []widgets.Item
	if accounts {
		groups, err := access.AccountGroups()
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			items = append(items, widgets.Item{ID: access.GroupMark + g.ID, Name: g.Name, Note: fmt.Sprintf("账号组   /   %d 项", len(g.Accounts))})
		}
	} else {
		for _, entry := range provider.Catalog() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			item := catalogItem(entry)
			item.Note += "   /   " + item.ID
			items = append(items, item)
		}
	}
	for _, p := range provider.All() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.Forgot || p.Hidden {
			continue
		}
		if !accounts {
			items = append(items, widgets.Item{ID: p.ID + "/*", Name: p.Shown() + " 的全部模型", Note: p.ID + "/*"})
			continue
		}
		refs := p.AccountIDs()
		labels := credentialLabels(&p, refs, reveal)
		for _, ref := range refs {
			note := p.Shown() + "   /   订阅账号"
			if ref.Key {
				note = p.Shown() + "   /   上游密钥"
			}
			items = append(items, widgets.Item{ID: p.ID + "/" + ref.ID, Name: labels[ref.ID], Note: note})
		}
	}
	if accounts {
		// RemoteAccountNames reads only Magpie's existing cache.
		remote := provider.RemoteAccountNames()
		for _, id := range slices.Sorted(maps.Keys(remote)) {
			name := remote[id]
			if !reveal {
				name = widgets.OpaqueName(stats.AccountID("gateway", id))
			}
			items = append(items, widgets.Item{ID: id, Name: name, Note: "远程   /   " + id[:strings.LastIndexByte(id, '/')]})
		}
	}
	return items, ctx.Err()
}

type keyScope struct {
	key      Caller
	kind     scopeKind
	catalog  []widgets.Item
	items    []widgets.Item
	values   []string
	mode     string
	text     string
	query    string
	filtered []int
}

func (d *Manager) editKeyScope(k Caller, kind scopeKind) {
	title := string(kind) + "   /   " + k.Name
	reveal := d.Options.RevealAccounts
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		catalog, err := scopeCatalog(ctx, kind, reveal)
		if err != nil {
			return nil, err
		}
		edit := newKeyScope(k, kind, catalog)
		return &core.Sheet{Title: title, Body: edit.view, Apply: edit.save}, nil
	})
}

func newKeyScope(k Caller, kind scopeKind, catalog []widgets.Item) *keyScope {
	e := &keyScope{key: k, kind: kind, catalog: catalog}
	values := k.Models
	switch kind {
	case scopeAccounts:
		values = k.Accounts
	case scopeMCP:
		values = k.MCP
	}
	if len(values) > 0 {
		e.mode = "list"
		e.values = slices.Clone(values)
	}
	if e.offValue() != "" && slices.Equal(values, []string{e.offValue()}) {
		e.mode, e.values = "off", nil
	}
	e.buildRows()
	return e
}

func (e *keyScope) buildRows() {
	// Keep saved patterns and unavailable items visible and removable.
	// Toggling a row never reconstructs the other rules from the catalog.
	// A nil entry marks an ID already added to the visible rows.
	byID := make(map[string]*widgets.Item, len(e.catalog))
	for i := range e.catalog {
		byID[e.catalog[i].ID] = &e.catalog[i]
	}
	e.items = e.items[:0]
	for _, value := range e.values {
		id := value
		if e.kind == scopeAccounts && accountExcluded(value) {
			start := strings.LastIndexByte(value, '/') + 1
			id = value[:start] + strings.TrimPrefix(value[start:], access.ExcludeMark)
		}
		item, known := byID[id]
		if known && item == nil {
			continue
		}
		if !known {
			item = &widgets.Item{ID: id, Name: id, Note: "手动规则"}
			if e.kind == scopeAccounts {
				item.Name, item.Note = widgets.OpaqueName(stats.AccountID("gateway", id)), "当前目录中找不到此账号或组"
			}
		}
		e.items = append(e.items, *item)
		byID[id] = nil
	}
	for _, item := range e.catalog {
		if byID[item.ID] != nil {
			e.items = append(e.items, item)
			byID[item.ID] = nil
		}
	}
	e.filter()
}

func (e *keyScope) filter() {
	e.filtered = e.filtered[:0]
	for i, item := range e.items {
		id := item.ID
		if e.kind == scopeAccounts {
			id, _, _ = strings.Cut(id, "/")
		}
		if widgets.Matches(e.query, item.Name, item.Note, id) {
			e.filtered = append(e.filtered, i)
		}
	}
}

func scopeLines(text string, kind scopeKind) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// MCP tool names and regular expressions may contain commas or spaces.
		entries := []string{line}
		if kind != scopeMCP && !access.IsPattern(line) {
			entries = widgets.SplitList(line)
		}
		for _, value := range entries {
			if !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	return out
}

func (e *keyScope) offValue() string {
	switch e.kind {
	case scopeModels:
		return access.NoModels
	case scopeMCP:
		return access.NoMCP
	}
	return ""
}

func (e *keyScope) changeMode(mode string) {
	if e.mode == "text" {
		e.values = scopeLines(e.text, e.kind)
		if e.offValue() != "" && mode == "list" && slices.Equal(e.values, []string{e.offValue()}) {
			mode = "off"
		}
	}
	e.mode = mode
	switch mode {
	case "text":
		e.text = strings.Join(e.values, "\n")
	case "list":
		e.buildRows()
	default:
		e.values = nil
		e.buildRows()
	}
}

func (e *keyScope) choose(id, value string) {
	e.mode = "list"
	excluded := excludeAccount(id)
	e.values = slices.DeleteFunc(e.values, func(v string) bool {
		if e.kind == scopeMCP && !strings.Contains(id, "/") && value != "" && strings.HasPrefix(v, id+"/") {
			return true
		}
		return v == id || e.kind == scopeAccounts && v == excluded
	})
	if value != "" {
		e.values = append(e.values, value)
	}
}

func (e *keyScope) save(ctx context.Context) (string, error) {
	values := e.values
	switch e.mode {
	case "off":
		values = []string{e.offValue()}
	case "text":
		values = scopeLines(e.text, e.kind)
	}
	if len(values) == 0 && e.mode != "" {
		return "", errors.New("请先选择或输入规则，恢复默认范围请点「默认」")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if e.kind == scopeMCP {
		clean, err := access.CleanMCP(values)
		if err != nil {
			return "", errors.New("请检查服务名和工具名，最多允许 500 项")
		}
		if len(clean) == 0 && e.mode != "" {
			return "", errors.New("请选择服务或工具")
		}
		return e.key.update("mcp-key", access.Change{MCP: clean})
	}
	if e.kind == scopeAccounts {
		return e.key.update("accounts-key", access.Change{Accounts: values})
	}
	return e.key.update("models-key", access.Change{Models: values})
}

func (e *keyScope) view(c *ui.Context) {
	modes := []widgets.NamedValue{{Name: "默认"}, {Value: "list", Name: "指定"}, {Value: "text", Name: "手动"}}
	if e.kind == scopeMCP {
		modes = append(modes, widgets.NamedValue{Value: "off", Name: "禁用 MCP"})
	} else if e.kind == scopeModels {
		modes = append(modes, widgets.NamedValue{Value: "off", Name: "禁用模型"})
	}
	widgets.Row(c, 44).Gap(8).Children(func() {
		widgets.ChoiceBar(c, "授权范围", e.mode, modes, false, e.changeMode)
		ui.Spacer(c)
		if e.mode == "list" {
			widgets.Label(c, fmt.Sprintf("已选 %d 项", len(e.values)), 13, widgets.Body)
		}
	})
	e.key.sharedNote(c)
	_, height := c.Size()
	switch e.mode {
	case "off":
		if e.kind == scopeMCP {
			widgets.Paragraph(c, "这把密钥将无法调用任何 MCP 工具。")
		} else {
			widgets.Paragraph(c, "这把密钥将无法调用任何模型。")
		}
		return
	case "text":
		hint := "每行填写模型、供应商通配符、路由组或 re: 正则表达式。"
		if e.kind == scopeMCP {
			hint = "每行填写服务名或 服务名/工具名。选择整个服务会包含它的全部工具。"
		} else if e.kind == scopeAccounts {
			hint = "每行填写 供应商/账号ID 或 @账号组。用 供应商/!账号ID 或 !@账号组 排除。"
		}
		widgets.Paragraph(c, hint)
		widgets.Area(c, "授权列表", &e.text, max(100, height-324))
		return
	}
	hint := "搜索模型、供应商或路由组"
	info := "可选择单个模型或供应商的全部模型"
	if e.kind == scopeMCP {
		hint = "搜索 MCP 服务、工具"
		info = "选择整个服务将开放其所有工具。未列出的工具可手动填写。"
	} else if e.kind == scopeAccounts {
		hint = "搜索账号、密钥、供应商或账号组"
		info = "同一供应商只用指定项，排除项始终跳过"
	} else if slices.ContainsFunc(e.key.Accounts, func(v string) bool { return !accountExcluded(v) }) {
		info = "指定了账号的供应商默认开放其全部模型，可在这里缩小范围"
	}
	widgets.Row(c, 45).Gap(8).Children(func() {
		input := widgets.Flex(widgets.SearchField(c, "搜索授权范围", &e.query, hint)).Label(i18n.T("搜索授权范围")).OnChange(e.filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			input.Focus()
		}
		if e.query != "" {
			widgets.Quick(c, "close", "清除授权搜索", func() { e.query = ""; e.filter() })
		}
	})
	widgets.Label(c, info, 13, widgets.Body).MarginBottom(9)
	widgets.Rule(c)
	if len(e.filtered) == 0 {
		widgets.Empty(c, "没有匹配项，可手动填写规则")
		return
	}
	ui.List(c.Key(e.query), nil, len(e.filtered), func(i int) {
		item := e.items[e.filtered[i]]
		widgets.Row(c.Key(item.ID), 49).PaddingX(5).Gap(8).Children(func() {
			if e.kind == scopeAccounts {
				e.accountRow(c, item)
			} else {
				e.scopeRow(c, item)
			}
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(e.filtered))*50, max(100, height-302)))
}

func (e *keyScope) accountRow(c *ui.Context, item widgets.Item) {
	catalogLabel(c, item)
	exclude := excludeAccount(item.ID)
	modes := []widgets.NamedValue{{Name: "默认"}, {Value: item.ID, Name: "指定"}, {Value: exclude, Name: "排除"}}
	current := ""
	if slices.Contains(e.values, exclude) {
		current = exclude
	} else if slices.Contains(e.values, item.ID) {
		current = item.ID
	}
	label := item.ID
	if strings.Contains(label, "/") && strings.Contains(label, "@") {
		label = item.Name
	}
	widgets.ChoiceBar(c, "授权账号 "+label, current, modes, false, func(v string) { e.choose(item.ID, v) })
}

func (e *keyScope) scopeRow(c *ui.Context, item widgets.Item) {
	label := "模型 "
	if e.kind == scopeMCP {
		label = "MCP "
		if server, _, tool := strings.Cut(item.ID, "/"); tool && slices.Contains(e.values, server) {
			widgets.Icon(c, "ok", 16, widgets.Body)
			catalogLabel(c, item)
			widgets.Label(c, "随服务授权", 12, widgets.Body)
			return
		}
	}
	checked := slices.Contains(e.values, item.ID)
	toggle := func() {
		value := item.ID
		if checked {
			value = ""
		}
		e.choose(item.ID, value)
	}
	on := checked
	ui.Checkbox(c.Key(item.ID), &on, "").Label(i18n.T("授权" + label + item.ID)).OnChange(toggle)
	widgets.Flex(widgets.TextAction(c, "切换授权"+label+item.ID, toggle)).Height(45).Children(func() { catalogLabel(c, item) })
}
