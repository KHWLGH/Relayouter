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
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func modelScopeSummary(k Caller) string {
	switch {
	case slices.Equal(k.Models, []string{access.NoModels}):
		return "禁止调用模型"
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

func scopeCatalog(ctx context.Context, accounts, reveal bool) ([]widgets.Item, error) {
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
			source := "路由组"
			if entry.Group == "" {
				source = entry.Provider.Shown()
			}
			items = append(items, widgets.Item{ID: entry.ID, Name: widgets.Fallback(entry.Name, entry.ID), Note: source + "   /   " + entry.ID})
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
	accounts bool
	catalog  []widgets.Item
	items    []widgets.Item
	values   []string
	mode     string
	text     string
	query    string
	filtered []int
}

func (d *Manager) editKeyScope(k Caller, accounts bool) {
	title := "模型范围"
	if accounts {
		title = "账号范围"
	}
	title += "   /   " + k.Name
	reveal := d.Options.RevealAccounts
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		catalog, err := scopeCatalog(ctx, accounts, reveal)
		if err != nil {
			return nil, err
		}
		edit := newKeyScope(k, accounts, catalog)
		return &core.Sheet{Title: title, Body: edit.view, Apply: edit.save}, nil
	})
}

func newKeyScope(k Caller, accounts bool, catalog []widgets.Item) *keyScope {
	e := &keyScope{key: k, accounts: accounts, catalog: catalog}
	values := k.Models
	if accounts {
		values = k.Accounts
	}
	if len(values) > 0 {
		e.mode = "list"
		e.values = slices.Clone(values)
	}
	if !accounts && slices.Equal(values, []string{access.NoModels}) {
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
		if e.accounts && accountExcluded(value) {
			start := strings.LastIndexByte(value, '/') + 1
			id = value[:start] + strings.TrimPrefix(value[start:], access.ExcludeMark)
		}
		item, known := byID[id]
		if known && item == nil {
			continue
		}
		if !known {
			item = &widgets.Item{ID: id, Name: id, Note: "手动规则"}
			if e.accounts {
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
		if e.accounts {
			id, _, _ = strings.Cut(id, "/")
		}
		if widgets.Matches(e.query, item.Name, item.Note, id) {
			e.filtered = append(e.filtered, i)
		}
	}
}

func scopeLines(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		// A regular expression can contain commas, as in {2,4}.
		entries := []string{line}
		if !access.IsPattern(line) {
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

func (e *keyScope) changeMode(mode string) {
	if e.mode == "text" {
		e.values = scopeLines(e.text)
		if !e.accounts && mode == "list" && slices.Equal(e.values, []string{access.NoModels}) {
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
		return v == id || e.accounts && v == excluded
	})
	if value != "" {
		e.values = append(e.values, value)
	}
}

func (e *keyScope) save(ctx context.Context) (string, error) {
	values := e.values
	switch e.mode {
	case "off":
		values = []string{access.NoModels}
	case "text":
		values = scopeLines(e.text)
	}
	if len(values) == 0 && e.mode != "" {
		return "", errors.New("请先选择或输入规则，恢复默认范围请点「默认」")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if e.accounts {
		return e.key.update("accounts-key", access.Change{Accounts: values})
	}
	return e.key.update("models-key", access.Change{Models: values})
}

func (e *keyScope) view(c *ui.Context) {
	modes := []widgets.NamedValue{{Name: "默认"}, {Value: "list", Name: "指定"}, {Value: "text", Name: "手动"}}
	if !e.accounts {
		modes = append(modes, widgets.NamedValue{Value: "off", Name: "禁用模型"})
	}
	widgets.Row(c, 44).Gap(8).Children(func() {
		widgets.ChoiceBar(c, "授权范围", e.mode, modes, false, e.changeMode)
		ui.Spacer(c)
		if e.mode == "list" {
			widgets.Label(c, fmt.Sprintf("已选 %d 项", len(e.values)), 13, widgets.Body)
		}
	})
	if e.key.Group != "" {
		widgets.Label(c, "将同步到密钥组   /   "+e.key.Group, 13, widgets.Body).MarginBottom(8)
	}
	_, height := c.Size()
	switch e.mode {
	case "off":
		widgets.Paragraph(c, "这把密钥将无法调用任何模型。")
		return
	case "text":
		hint := "每行填写模型、供应商通配符、路由组或 re: 正则表达式。"
		if e.accounts {
			hint = "每行填写 供应商/账号ID 或 @账号组。用 供应商/!账号ID 或 !@账号组 排除。"
		}
		widgets.Paragraph(c, hint)
		widgets.Area(c, "授权列表", &e.text, max(100, height-324))
		return
	}
	hint := "搜索模型、供应商或路由组"
	info := "可选择单个模型或供应商的全部模型"
	if e.accounts {
		hint = "搜索账号、密钥、供应商或账号组"
		info = "同一供应商只用指定项，排除项始终跳过"
	} else if slices.ContainsFunc(e.key.Accounts, func(v string) bool { return !accountExcluded(v) }) {
		info = "指定了账号的供应商默认开放其全部模型，可在这里缩小范围"
	}
	widgets.Row(c, 45).Gap(8).Children(func() {
		input := widgets.Flex(widgets.SearchField(c, "搜索授权范围", &e.query, hint)).Label("搜索授权范围").OnChange(e.filter)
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
			if e.accounts {
				e.accountRow(c, item)
			} else {
				e.modelRow(c, item)
			}
		})
		widgets.Rule(c)
	}).FillWidth().Height(min(float32(len(e.filtered))*50, max(100, height-302)))
}

func scopeLabel(c *ui.Context, item widgets.Item) {
	widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
		widgets.Label(c, item.Name, 14, widgets.Ink).FontWeight(600).Tooltip(item.Name)
		widgets.Label(c, item.Note, 12, widgets.Body).Tooltip(item.Note)
	})
}

func (e *keyScope) accountRow(c *ui.Context, item widgets.Item) {
	scopeLabel(c, item)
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

func (e *keyScope) modelRow(c *ui.Context, item widgets.Item) {
	checked := slices.Contains(e.values, item.ID)
	toggle := func() {
		value := item.ID
		if checked {
			value = ""
		}
		e.choose(item.ID, value)
	}
	on := checked
	ui.Checkbox(c.Key(item.ID), &on, "").Label("授权模型 " + item.ID).OnChange(toggle)
	widgets.Flex(widgets.Action(c, "切换授权模型 "+item.ID, toggle)).Height(45).Children(func() { scopeLabel(c, item) })
}
