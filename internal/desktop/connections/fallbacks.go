package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Manager) fallbackRow(c *ui.Context, p ProviderInfo) {
	summary := "未设置"
	switch {
	case p.fallbacks > 0 && p.globalFallbacks > 0:
		summary = fmt.Sprintf("%d 项   /   全局 %d 项", p.fallbacks, p.globalFallbacks)
	case p.fallbacks > 0:
		summary = fmt.Sprintf("%d 项", p.fallbacks)
	case p.globalFallbacks > 0:
		summary = fmt.Sprintf("全局 %d 项", p.globalFallbacks)
	}
	d.providerRule(c, "路由组", "备用模型", summary, "调整上游限流或故障时的转交顺序", func() {
		d.editFallbacks("备用模型   /   "+p.Name, p)
	})
}

func (d *Manager) EditGlobalFallbacks() {
	d.editFallbacks("全局备用模型", ProviderInfo{})
}

func (d *Manager) editFallbacks(title string, source ProviderInfo) {
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		e, err := readFallbacks(ctx, source)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: title, Body: e.view, Apply: e.save}, nil
	})
}

type fallbackEditor struct {
	id, host        string
	original, order []string
	global          []string
	after           string
	items           map[string]widgets.Item
	catalog, add    []widgets.NamedValue
	list            ui.ListState
	mode, text      string
}

func readFallbacks(ctx context.Context, source ProviderInfo) (*fallbackEditor, error) {
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	defer provider.Hold()()
	e := &fallbackEditor{id: source.ID, host: source.Host, original: s.Fallback}
	if source.ID != "" {
		p, err := e.current()
		if err != nil {
			return nil, err
		}
		e.original, e.global = p.Fallback, s.Fallback
	}
	e.order = slices.Clone(e.original)
	e.items = make(map[string]widgets.Item)
	for _, entry := range provider.Catalog() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item := catalogItem(entry)
		e.items[item.ID] = item
		name := item.ID + "   ·   " + item.Note
		if item.Name != item.ID && item.Name != entry.Model {
			name += "   " + item.Name
		}
		e.catalog = append(e.catalog, widgets.NamedValue{Value: item.ID, Name: name})
	}
	e.list.Key = func(i int) any { return e.order[i] }
	e.list.KeepOffset = true
	e.list.Reorder = func(rows []int, before int) {
		if len(rows) == 1 {
			moveRow(e.order, rows[0], before)
		}
	}
	e.refresh()
	return e, ctx.Err()
}

func (e *fallbackEditor) current() (*provider.Provider, error) {
	p, err := provider.Find(e.id)
	if err != nil {
		return nil, err
	}
	if p.ID != e.id || p.Host() != e.host || p.Forgot || p.Hidden {
		return nil, core.ErrChanged
	}
	return p, nil
}

// The two lists are independent. Magpie tries a shared entry only if this
// provider did not already name it. Do not copy inherited IDs into a save.
func (e *fallbackEditor) refresh() {
	used := make(map[string]bool, len(e.order))
	for _, id := range e.order {
		used[id] = true
	}
	e.add = e.add[:0]
	for _, v := range e.catalog {
		if !used[v.Value] {
			e.add = append(e.add, v)
		}
	}
	var after []string
	for _, id := range e.global {
		if !used[id] {
			after = append(after, id)
		}
	}
	e.after = strings.Join(after, "  →  ")
}

func (e *fallbackEditor) appendModel(id string) {
	if _, ok := e.items[id]; !ok || slices.Contains(e.order, id) {
		return
	}
	e.order = append(e.order, id)
	e.list.ScrollIntoView(len(e.order) - 1)
	e.refresh()
}

func (e *fallbackEditor) values() []string {
	if e.mode != "text" {
		return e.order
	}
	var ids []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(e.text, "\n") {
		id := strings.TrimSpace(line)
		if id != "" && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids
}

func (e *fallbackEditor) changeMode(mode string) {
	e.order = e.values()
	e.mode = mode
	if mode == "text" {
		e.text = strings.Join(e.order, "\n")
	} else {
		e.refresh()
	}
}

func (e *fallbackEditor) save(ctx context.Context) (string, error) {
	if err := provider.FileError(); err != nil {
		return "", err
	}
	next := e.values()
	// Recheck newly added routes on the worker. A previously saved
	// destination can be offline while the user edits a different row.
	for _, id := range next {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if slices.Contains(e.original, id) {
			continue
		}
		if _, _, ok := provider.FallbackGroup(id); ok {
			continue
		}
		if _, _, ok := provider.ResolveRoute(id); !ok || !strings.Contains(id, "/") {
			return "", fmt.Errorf("备用模型或路由组当前不可用，请检查 %s", id)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if e.id == "" {
		return "", settings.Edit(func(s *settings.Settings) error {
			if !slices.Equal(s.Fallback, e.original) {
				return core.ErrChanged
			}
			s.Fallback = next
			return nil
		})
	}
	p, err := e.current()
	if err != nil {
		return "", err
	}
	if !slices.Equal(p.Fallback, e.original) {
		return "", core.ErrChanged
	}
	if slices.Equal(p.Fallback, next) {
		return "", nil
	}
	p.Fallback = next
	return "", provider.Save(*p)
}

func (e *fallbackEditor) view(c *ui.Context) {
	hint := "遇到限流、额度用尽或上游故障时，按顺序尝试备用模型。"
	if e.id == "" {
		hint = "各供应商先尝试自己的备用模型，再按以下顺序转交。"
	}
	widgets.Label(c, hint, 14, widgets.Body)
	widgets.Row(c, 56).Gap(12).Children(func() {
		modes := []widgets.NamedValue{{Name: "列表"}, {Value: "text", Name: "手动"}}
		widgets.ChoiceBar(c, "备用模型编辑", e.mode, modes, false, e.changeMode)
		ui.Spacer(c)
		if e.mode == "" {
			widgets.PickValue(c, "添加备用模型", "plus", "添加模型或路由组", "", e.add, e.appendModel).
				Width(166).Disabled(len(e.add) == 0)
		}
	})
	_, h := c.Size()
	if e.mode == "text" {
		widgets.Area(c, "每行一个 供应商/模型 或 group/组名", &e.text, max(100, h-308))
		return
	}
	widgets.Rule(c)
	if len(e.order) == 0 {
		widgets.Empty(c, "尚未添加备用模型")
	} else {
		ui.List(c.Key("备用顺序"), &e.list, len(e.order), func(i int) {
			id := e.order[i]
			item, found := e.items[id]
			if !found {
				item = widgets.Item{ID: id, Name: id, Note: "当前模型列表中未列出"}
			} else {
				item.Note += "   /   " + id
			}
			widgets.Row(c.Key(id), 51).Gap(8).PaddingX(3).Children(func() {
				dragHandle(c, id)
				widgets.Label(c, fmt.Sprint(i+1), 13, widgets.Body).Width(20)
				catalogLabel(c, item)
				widgets.Quick(c, "up", "备用模型移到首位 "+id, func() {
					moveRow(e.order, i, 0)
					e.list.ScrollTo(0, ui.Start)
				}).Disabled(i == 0).Tooltip("移到首位")
				widgets.Quick(c, "close", "移除备用模型 "+id, func() {
					e.order = slices.Delete(e.order, i, i+1)
					e.refresh()
				}).Tooltip("移除")
			})
			widgets.Rule(c)
		}).FillWidth().Height(min(float32(len(e.order))*52, max(104, h-298)))
	}
	if e.after != "" {
		widgets.Row(c, 45).Gap(12).Children(func() {
			widgets.Label(c, "全局备用", 13, widgets.Body)
			widgets.Flex(widgets.Label(c, e.after, 13, widgets.Ink)).Tooltip(e.after)
		})
	}
}
