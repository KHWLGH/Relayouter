package preferences

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Editor) editSearchModels(field Preference) {
	d.Host.Prepare(field.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		defer provider.Hold()()
		e := newSearchModelEditor(s, gateway.Searchers())
		initial := slices.Clone(e.order)
		return &core.Sheet{Title: field.Title, Body: e.view, Apply: e.save, Dirty: func() bool {
			return !slices.Equal(e.values(), initial)
		}, Success: func(string) {
			d.Tell("已保存备用搜索模型")
		}}, ctx.Err()
	})
}

const (
	searchModelRowHeight = 44
	searchModelUnlisted  = "当前搜索模型列表中未列出"
)

type searchModelEditor struct {
	primary           string
	original, order   []string
	choices, matches  []string
	labels            map[string]string
	mode, text, query string
	selected, results ui.ListState
}

func newSearchModelEditor(s settings.Settings, searchers []gateway.SearcherChoice) *searchModelEditor {
	e := &searchModelEditor{primary: strings.TrimSpace(s.Searcher), original: s.SearcherThen, labels: make(map[string]string)}
	add := func(id, label string) {
		if id == "" || id == "off" || id == e.primary || e.labels[id] != "" {
			return
		}
		e.choices = append(e.choices, id)
		e.labels[id] = label
	}
	for _, choice := range searchers {
		id := choice.Provider.ID
		name := cmp.Or(choice.Provider.Shown(), id)
		// A bare provider follows its current default, even if the model changes.
		if choice.Service {
			add(id, name+"搜索服务")
			continue
		}
		add(id, name+"（自动选择模型）")
		if choice.Search {
			add(id+"/@search", name+" 的 ChatGPT 搜索")
		}
		for _, model := range choice.Models {
			ref := id + "/" + model.ID
			add(ref, name+"  "+cmp.Or(s.ModelNames[ref], model.Name, model.ID))
		}
	}
	e.order = e.clean(e.original)
	// Let the user restore a removed offline entry before saving.
	for _, id := range e.order {
		add(id, searchModelUnlisted)
	}
	e.selected.Key = func(i int) any { return e.order[i] }
	e.selected.KeepOffset = true
	e.selected.Reorder = e.reorder
	e.results.Key = func(i int) any { return e.matches[i] }
	e.results.KeepOffset = true
	e.filter()
	return e
}

// Match Magpie's normalization before assigning stable list keys. Keep the
// unmodified snapshot for the comparison under the settings file lock.
func (e *searchModelEditor) clean(ids []string) []string {
	seen := map[string]bool{"": true, "off": true, e.primary: true}
	var order []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	return order
}

func searchModelSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[strings.TrimSpace(id)] = true
	}
	return set
}

func (e *searchModelEditor) filter() {
	selected := searchModelSet(e.order)
	e.matches = e.matches[:0]
	for _, id := range e.choices {
		if !selected[id] && widgets.Matches(e.query, id, e.labels[id]) {
			e.matches = append(e.matches, id)
		}
	}
}

func (e *searchModelEditor) reorder(rows []int, before int) {
	if len(rows) != 1 || before < 0 || before > len(e.order) {
		return
	}
	from := rows[0]
	if from < 0 || from >= len(e.order) {
		return
	}
	if before > from {
		before--
	}
	id := e.order[from]
	e.order = slices.Delete(e.order, from, from+1)
	e.order = slices.Insert(e.order, before, id)
}

func (e *searchModelEditor) values() []string {
	if e.mode == "text" {
		return e.clean(strings.Split(e.text, "\n"))
	}
	return e.order
}

func (e *searchModelEditor) changeMode(mode string) {
	if mode == "text" {
		e.text = strings.Join(e.order, "\n")
	} else {
		e.order = e.values()
		e.filter()
	}
	e.mode = mode
}

func (e *searchModelEditor) save(ctx context.Context) (string, error) {
	next := e.values()
	previous := searchModelSet(e.original)
	// As in settingsapi.Merge, only newly named providers must be available.
	// Searchers reads settings, so resolve them before acquiring the write lock.
	var available map[string]bool
	for _, id := range next {
		if previous[id] {
			continue
		}
		if available == nil {
			available = make(map[string]bool)
			for _, choice := range gateway.Searchers() {
				available[choice.Provider.ID] = true
			}
		}
		pid, _, _ := strings.Cut(id, "/")
		if !available[pid] {
			return "", fmt.Errorf("供应商 %s 当前无法用于联网搜索，请检查 %s", pid, id)
		}
	}
	return "", settings.Edit(func(s *settings.Settings) error {
		if strings.TrimSpace(s.Searcher) != e.primary || !slices.Equal(s.SearcherThen, e.original) {
			return core.ErrChanged
		}
		s.SearcherThen = next
		return ctx.Err()
	})
}

func (e *searchModelEditor) view(c *ui.Context) {
	hint := "主模型搜索失败或没有结果时，按下列顺序尝试。"
	if e.primary == "" || e.primary == "off" {
		hint = "在「搜索模型」中指定主模型后，备用顺序才会生效。"
	}
	widgets.Label(c, hint, 14, widgets.Body)
	widgets.Row(c, 50).Gap(10).Children(func() {
		modes := []widgets.NamedValue{{Name: "列表"}, {Value: "text", Name: "手动"}}
		widgets.ChoiceBar(c, "备用搜索模型编辑", e.mode, modes, false, e.changeMode)
		ui.Spacer(c)
		if e.mode == "" && len(e.order) > 0 {
			widgets.Button(c, "清空列表", false, func() {
				e.order = nil
				e.filter()
			})
		}
	})
	_, h := c.Size()
	if e.mode == "text" {
		widgets.Area(c, "每行一项，填写供应商 ID 或 供应商/模型", &e.text, max(100, h-308))
		return
	}
	widgets.Rule(c)
	// Leave at least two visible rows in each scrollable list.
	space := max(4*searchModelRowHeight, h-320)
	selectedHeight := min(float32(max(1, len(e.order)))*searchModelRowHeight, space-2*searchModelRowHeight)
	if len(e.order) == 0 {
		widgets.Row(c, searchModelRowHeight).Center().Children(func() { widgets.Label(c, "尚未添加备用搜索模型", 14, widgets.Body) })
	} else {
		ui.List(c.Key("备用搜索顺序"), &e.selected, len(e.order), func(i int) {
			id := e.order[i]
			widgets.Row(c.Key(id), searchModelRowHeight).Gap(8).Children(func() {
				widgets.Tip(c, ui.Box(c).Label(i18n.T("拖动排序 ")+id).Size(24, 38).Center().Cursor(ui.CursorGrab), "拖动排序").Children(func() {
					widgets.Icon(c, "grip", 17, widgets.Body)
				})
				widgets.Label(c, fmt.Sprint(i+1), 13, widgets.Body).Width(20)
				e.modelLabel(c, id)
				widgets.Tip(c, widgets.IconAction(c, "close", "移除备用搜索模型 "+id, func() {
					e.order = slices.Delete(e.order, i, i+1)
					e.filter()
				}), "移除")
			})
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(selectedHeight)
	}
	widgets.Rule(c)
	e.picker(c, space-selectedHeight)
}

func (e *searchModelEditor) modelLabel(c *ui.Context, id string) {
	note := cmp.Or(e.labels[id], searchModelUnlisted)
	widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
		widgets.Tip(c, widgets.Label(c, id, 14, widgets.Ink), id)
		widgets.Tip(c, widgets.Label(c, note, 12, widgets.Body), note)
	})
}

func (e *searchModelEditor) picker(c *ui.Context, height float32) {
	searchChanged := func() {
		e.filter()
		e.results.ScrollTo(0, ui.Start)
	}
	widgets.Row(c, 48).Gap(8).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "查找备用搜索模型", &e.query, "搜索供应商、模型名称或 ID")).
			Label("查找备用搜索模型").OnChange(searchChanged)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if e.query != "" {
			widgets.Quick(c, "close", "清除模型搜索", func() {
				e.query = ""
				searchChanged()
			})
		}
	})
	if len(e.matches) == 0 {
		message := "没有可添加的搜索模型"
		if e.query != "" {
			message = "没有匹配的可选模型"
		}
		widgets.Label(c, message, 14, widgets.Body)
		return
	}
	ui.List(c.Key("搜索模型候选"), &e.results, len(e.matches), func(i int) {
		id := e.matches[i]
		widgets.Action(c, "添加备用搜索模型 "+id, func() {
			e.order = append(e.order, id)
			e.selected.ScrollIntoView(len(e.order) - 1)
			e.filter()
		}).FillWidth().Height(searchModelRowHeight).PaddingX(5).Gap(10).Children(func() {
			widgets.Icon(c, "plus", 16, widgets.Body)
			e.modelLabel(c, id)
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(height, float32(len(e.matches))*searchModelRowHeight))
}
