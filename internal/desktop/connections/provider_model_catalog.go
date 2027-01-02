package connections

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var modelFilterIcon = widgets.Symbol("M3 5h18l-7 8v5l-4 2v-7L3 5Z")

func (l *modelList) categories(menu *ui.Menu) {
	var selected []string
	if l.filter != "" {
		selected = strings.Split(l.filter, ",")
	}
	for _, opt := range modelFilters {
		i := slices.Index(selected, opt.Value)
		if menu.Item(i18n.T(opt.Name)).Checked(i >= 0).Chosen() {
			if i < 0 {
				selected = append(selected, opt.Value)
			} else {
				selected = slices.Delete(selected, i, i+1)
			}
			l.filter = strings.Join(selected, ",")
		}
	}
}

func (e modelEditor) view(c *ui.Context) {
	p := e.draft.view
	if failed, ok := e.modelFailures[p.ID]; ok && e.creating == nil && e.writing == nil {
		e.showModelFailure(c, failed)
	}
	if e.chips.revision != e.draft.revision || e.chips.draft != e.draft {
		e.list.source = nil
	}
	var filter ui.Element
	widgets.Row(c, 36).Gap(5).Children(func() {
		widgets.Flex(ui.Row(c)).Height(30).Children(func() {
			search := widgets.SearchField(c, "模型查找", e.search, "搜索模型").Label(i18n.T("模型查找")).PaddingRight(32)
			if e.form == nil && e.focusModels {
				search.Focus()
				e.focusModels = false
			}
			if *e.search != "" {
				clear := func() { *e.search = ""; search.Focus() }
				search.PaddingRight(60).OnShortcut(0, ui.KeyEscape, clear)
				widgets.Quick(c, "close", "清除模型搜索", clear).Absolute().Top(1).Right(29)
			}
			filter = widgets.Action(c, "分类", nil).Absolute().Top(1).Right(1).Size(28, 28).PopoverMenuButton(e.list.categories)
			filter.Children(func() {
				ui.Icon(c, modelFilterIcon).Size(16, 16).TextColor(widgets.Body)
			})
		})
		off := p.listsOff
		if e.creating != nil {
			off = e.creating.listOff
		}
		if off {
			widgets.Quick(c, "edit", "拉取已关", func() {
				if e.creating != nil {
					e.creating.tab = "api"
				} else {
					e.OpenProviderSettings(p.ID, "api")
				}
			}).Disabled(e.busy)
		} else {
			refresh := identityAction(c, e.width < 280+widgets.LabelWidth(c, "拉取模型"), "refresh", "拉取模型", e.fetch).Disabled(e.busy)
			if at := p.modelState.listedAt; !at.IsZero() {
				widgets.RawTip(c, refresh, i18n.T("拉取模型")+"\n"+i18n.T("上次拉取")+"  "+at.Local().Format("2006-01-02 15:04"))
			}
		}
		widgets.MoreMenu(c, "模型批量操作", func(menu *ui.Menu) {
			e.batchMenu(menu, e.batchRows())
		}).Disabled(e.busy)
	})
	shown := e.list.rows(p, *e.search)
	tip := i18n.T("分类")
	if *e.search != "" || e.list.filter != "" {
		tip += " · " + i18n.F("匹配 %d 个", len(shown))
	}
	widgets.RawTip(c, filter, tip)
	// Keep a saved automatic policy distinct from temporary filters.
	policy := p.Mode == "none" || p.Mode == "best" || p.Mode == "free"
	if policy || e.list.filter != "" {
		widgets.Row(c, 28).Gap(6).Children(func() {
			if policy {
				hint := i18n.T("模型范围") + " · " + i18n.T(widgets.NameOf(modelModes, p.Mode))
				widgets.RawTip(c, widgets.RawLabel(c, hint, 12, widgets.Body), hint)
			}
			if e.list.filter != "" {
				var labels []string
				for value := range strings.SplitSeq(e.list.filter, ",") {
					labels = append(labels, i18n.T(widgets.NameOf(modelFilters, value)))
				}
				hint := strings.Join(labels, "  /  ")
				widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, hint, 12, widgets.Ink)), hint)
				widgets.Quick(c, "close", "清除筛选", func() { e.list.filter = "" })
			}
		})
	}
	widgets.Rule(c)
	e.renderChips(c, shown)
	widgets.Rule(c)
	widgets.Row(c, 36).Gap(5).Children(func() {
		add := func() {
			if !e.selectionBusy() && strings.TrimSpace(e.input) != "" {
				if err := e.addInput(); err != nil {
					e.issue(err)
				}
			}
		}
		widgets.Flex(ui.Row(c)).Height(30).Children(func() {
			field := providerInput(c, "模型 ID", "添加模型 ID…", &e.input).FillWidth().Height(30).Disabled(e.selectionBusy()).OnSubmit(add)
			if strings.TrimSpace(e.input) != "" {
				field.PaddingRight(32)
				widgets.Quick(c, "plus", "添加模型", add).Absolute().Top(1).Right(1).Disabled(e.selectionBusy())
			}
		})
		if len(p.Models)+len(p.preferences) > 0 {
			identityAction(c, e.width < 280+widgets.LabelWidth(c, "模型设置"), "Advanced", "模型设置", func() { e.editModelPreferences("") }).Disabled(e.busy)
		}
	})
}
