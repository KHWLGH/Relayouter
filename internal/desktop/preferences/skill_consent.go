package preferences

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type skillConsent struct {
	original, draft map[string]string
	providers       map[string]string
	ids, filtered   []string
	query           string
	rows            ui.ListState
}

func readSkillConsent(s settings.Settings) *skillConsent {
	e := &skillConsent{original: s.TranslateSkills, draft: make(map[string]string), providers: make(map[string]string)}
	maps.Copy(e.draft, e.original)
	for _, p := range provider.All() {
		if p.On() && !p.DecideOnly() {
			e.providers[p.ID] = cmp.Or(p.Shown(), p.ID)
		}
	}
	e.ids = slices.Sorted(maps.Keys(e.original))
	for _, id := range slices.Sorted(maps.Keys(e.providers)) {
		if _, seen := e.original[id]; !seen {
			e.ids = append(e.ids, id)
		}
	}
	e.rows.Key = func(i int) any { return e.filtered[i] }
	e.filter()
	return e
}

func (e *skillConsent) filter() {
	e.filtered = e.filtered[:0]
	for _, id := range e.ids {
		if widgets.Matches(e.query, id, e.providers[id]) {
			e.filtered = append(e.filtered, id)
		}
	}
	e.rows.ScrollTo(0, ui.Start)
}

func (e *skillConsent) dirty() bool { return !maps.Equal(e.original, e.draft) }

func (e *skillConsent) save(ctx context.Context) (string, error) {
	for id, answer := range e.draft {
		if answer == settings.SkillsTranslated && e.original[id] != answer {
			p, err := provider.Find(id)
			if err != nil || !p.On() || p.DecideOnly() || cmp.Or(p.Shown(), id) != e.providers[id] {
				return "", core.ErrChanged
			}
		}
	}
	// settingsapi.Merge overlays answers and preserves omitted IDs. Replace
	// the checked snapshot under the settings lock so removals really stick.
	return "", settings.Edit(func(s *settings.Settings) error {
		if !maps.Equal(s.TranslateSkills, e.original) {
			return core.ErrChanged
		}
		s.TranslateSkills = maps.Clone(e.draft)
		return ctx.Err()
	})
}

func (e *skillConsent) view(c *ui.Context) {
	modelHint(c, "翻译时，技能简介会发送给已授权的供应商，可能产生费用。选择「拒绝」可停止授权，点击行末的移除按钮可清除记录。")
	if len(e.ids) == 0 {
		widgets.Empty(c, "暂无可用供应商或授权记录")
		return
	}
	widgets.Row(c, 54).Gap(10).Children(func() {
		widgets.Flex(widgets.SearchField(c, "查找翻译供应商", &e.query, "搜索供应商名称或 ID")).Label(i18n.T("查找翻译供应商")).OnChange(e.filter)
		widgets.Button(c, "清除全部记录", false, func() { clear(e.draft) }).Disabled(len(e.draft) == 0)
	})
	if len(e.filtered) == 0 {
		modelHint(c, "没有匹配的供应商")
		return
	}
	_, h := c.Size()
	const rowHeight = 54
	ui.List(c.Key("翻译授权"), &e.rows, len(e.filtered), func(i int) {
		id := e.filtered[i]
		name, available := e.providers[id]
		widgets.Row(c, rowHeight).Gap(7).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, cmp.Or(name, id), 14, widgets.Ink), id)
				note := id
				if !available {
					note = "供应商不可用"
				}
				if e.draft[id] == settings.SkillsWereTranslated {
					note = "历史授权已失效"
				} else if e.draft[id] == "" {
					note += "（未单独设置）"
				}
				widgets.Label(c, note, 12, widgets.Body)
			})
			choices := []widgets.NamedValue{{Value: settings.SkillsAsWritten, Name: "拒绝"}, {Value: settings.SkillsTranslated, Name: "允许"}}
			if !available {
				label := "未授权"
				if answer := e.draft[id]; answer == settings.SkillsTranslated || answer == settings.SkillsAsWritten {
					label = widgets.NameOf(choices, answer)
				}
				widgets.Label(c, label, 13, widgets.Body)
			} else {
				widgets.ChoiceBar(c, "技能翻译 "+id, e.draft[id], choices, false, func(v string) { e.draft[id] = v })
			}
			widgets.Quick(c, "close", "移除翻译记录 "+id, func() { delete(e.draft, id) }).Disabled(e.draft[id] == "")
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(float32(rowHeight*len(e.filtered)), max(2*rowHeight, h-300)))
}

func (d *Editor) editSkillConsent(f Preference) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		defer provider.Hold()()
		e := readSkillConsent(s)
		return &core.Sheet{Title: f.Title, Body: e.view, Dirty: e.dirty, Apply: e.save}, ctx.Err()
	})
}
