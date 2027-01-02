package connections

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func modelProtocolOptions(live *provider.Provider) []widgets.NamedValue {
	options := []widgets.NamedValue{{Name: "自动选择"}}
	if speaks := live.Speaks(); len(speaks) > 1 && !live.IsVertex() {
		for _, proto := range speaks {
			options = append(options, widgets.NamedValue{Value: string(proto), Name: widgets.NameOf(keyProtocols, string(proto))})
		}
	}
	if live.TakesDecideAPI() {
		options = append(options, widgets.NamedValue{Value: string(provider.DecideAPI), Name: "System One"})
	}
	return options
}

func imageOverride(images map[string]bool, ref string) string {
	on, ok := images[ref]
	if !ok {
		return ""
	}
	if on {
		return "on"
	}
	return "off"
}

type modelOverrides struct {
	proxyGuard                                       [32]byte
	name, api, images, kind                          string
	sameAs, upstream, price, proxy, efforts, decider string
	headers, note, prompt, tier                      string
	window, output                                   int
	levels                                           string // Ordered override, kept separate from the Agent-facing subset.
	fast, off                                        bool
}

func readOverrides(cfg *settings.Settings, ref string) modelOverrides {
	v := modelOverrides{name: cfg.ModelNames[ref], api: cfg.ModelAPIs[ref]}
	v.readOptions(cfg, ref)
	v.levels = strings.Join(cfg.ModelEffortOverrides[ref], ",")
	v.fast, v.off = cfg.ModelFastOffered[ref], cfg.ModelReasonless[ref]
	v.images = imageOverride(cfg.ModelImages, ref)
	return v
}

// The before value always belongs to the original, saved model. Reopening the
// sheet only changes the draft, including when it is nested in Add Provider.
type preferenceChange struct {
	before, after modelOverrides
}

type preferenceRow struct {
	model                 widgets.Item
	saved, initial, value modelOverrides
	capabilities          modelCapabilities
}

func (e modelEditor) editModelPreferences(id string) {
	draft, rev := e.draft, e.draft.revision
	p := draft.view
	var proposed *provider.Provider
	if e.creating != nil {
		v, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		// The typed provider ID may already belong to a different provider.
		v.ID = ""
		proposed = &v
		e.form.Issue = ""
	}
	e.Host.Prepare("模型设置", func(ctx context.Context) (*core.Sheet, error) {
		live := proposed
		cfg := &settings.Settings{}
		if live == nil {
			var err error
			live, err = draft.base.currentModels(ctx)
			if err != nil {
				return nil, err
			}
			cfg, err = settings.RefChecked()
			if err != nil {
				return nil, err
			}
		}
		rows := preferenceRows(p, cfg, id)
		if len(rows) == 0 {
			return nil, core.ErrChanged
		}
		prepareCapabilities(live, draft.fetched, rows)
		s := modelPreferenceSheet(p, rows, modelProtocolOptions(live), e)
		s.SubmitLocal = func() {
			if e.draft != draft || rev != draft.revision ||
				e.form == nil && e.modelPanels[e.info.ID] != e.providerModelPanel ||
				e.creating != nil && e.creating.modelPanel != e.providerModelPanel {
				s.Issue = core.ErrChanged.Error()
				return
			}
			if issue := s.Validate(); issue != "" {
				s.Issue = issue
				return
			}
			if s.Dirty() {
				draft.stagePreferences(rows)
			}
			e.Host.PromptSheet(e.form)
		}
		return s, ctx.Err()
	})
}

func preferenceRows(p ProviderInfo, cfg *settings.Settings, id string) []preferenceRow {
	rows := make([]preferenceRow, 0, len(p.Models))
	seen := make(map[string]bool)
	add := func(m widgets.Item) {
		if m.ID == "" || m.ID == "*" || seen[m.ID] || id != "" && m.ID != id {
			return
		}
		saved := readOverrides(cfg, p.ID+"/"+m.ID)
		saved.window = p.contexts[m.ID]
		value := saved
		if edit, ok := p.preferences[m.ID]; ok {
			saved, value = edit.before, edit.after
		} else if p.away[m.ID] {
			return
		}
		seen[m.ID] = true
		rows = append(rows, preferenceRow{model: m, saved: saved, initial: value, value: value})
	}
	if id == "" {
		for _, m := range p.Models {
			add(m)
		}
	} else if i := slices.IndexFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == id }); i >= 0 {
		add(p.AllModels[i])
	}
	// A refresh or a scope change can remove a row. Keep its pending edit
	// reachable, so it can be restored or reverted without losing other work.
	for _, key := range slices.Sorted(maps.Keys(p.preferences)) {
		add(widgets.Item{ID: key, Name: key})
	}
	return rows
}

func (d *providerModelDraft) stagePreferences(rows []preferenceRow) {
	apiChanged := false
	changes := maps.Clone(d.view.preferences)
	if changes == nil {
		changes = make(map[string]preferenceChange)
	}
	for _, r := range rows {
		if r.value == r.initial {
			continue
		}
		apiChanged = apiChanged || r.value.api != r.initial.api
		if r.value.name != r.saved.name {
			r.value.name = strings.Join(strings.Fields(r.value.name), " ")
		}
		if r.value.levels != "" && r.value.levels != r.initial.levels {
			r.value.off = false
		}
		if r.value.proxy == r.saved.proxy {
			r.value.proxyGuard = [32]byte{}
		}
		if r.value == r.saved {
			delete(changes, r.model.ID)
		} else {
			changes[r.model.ID] = preferenceChange{r.saved, r.value}
		}
	}
	d.view.preferences = changes
	if apiChanged {
		d.rebuild()
	} else {
		d.revision++
	}
}

func modelPreferenceSheet(p ProviderInfo, rows []preferenceRow, protocols []widgets.NamedValue, editors ...modelEditor) *core.Sheet {
	images := []widgets.NamedValue{{Name: "自动"}, {Name: "允许", Value: "on"}, {Name: "禁用", Value: "off"}}
	s := &core.Sheet{Title: "模型设置", Width: 680, Submit: "应用到草稿", Back: true, Transient: true}
	s.Dirty = func() bool {
		return slices.ContainsFunc(rows, func(r preferenceRow) bool { return r.value != r.initial })
	}
	s.Validate = func() string {
		for _, r := range rows {
			if r.value.levels != r.saved.levels && slices.Contains(strings.Split(r.value.levels, ","), provider.PersistentEffort) && !slices.Contains(r.supportedLevels(), provider.PersistentEffort) {
				return i18n.F("模型 %s 需要使用 Responses 协议才能启用「持续」", r.model.ID)
			}
			if r.value.name != r.initial.name && utf8.RuneCountInString(strings.Join(strings.Fields(r.value.name), " ")) > 80 {
				return i18n.F("模型 %s 的别名不能超过 80 个字符", r.model.ID)
			}
		}
		return ""
	}
	hasAPI := len(protocols) > 1 || slices.ContainsFunc(rows, func(r preferenceRow) bool { return r.initial.api != "" || r.saved.api != "" })
	var active *preferenceRow
	hasCapabilities := slices.ContainsFunc(rows, func(r preferenceRow) bool { return r.canEditCapabilities() })
	var query, last string
	var shown []*preferenceRow
	var scroll ui.ListState
	s.Body = func(c *ui.Context) {
		if active != nil {
			active.editCapabilities(c, func() { active = nil })
			return
		}
		widgets.Row(c, 36).Gap(8).Children(func() {
			if len(rows) > 1 {
				search := widgets.Flex(widgets.SearchField(c, "搜索模型", &query, i18n.F("搜索 %d 个模型", len(rows)))).Label(i18n.T("搜索模型"))
				if query != "" {
					clear := func() { query = ""; search.Focus() }
					search.OnShortcut(0, ui.KeyEscape, clear)
					widgets.Quick(c, "close", "清除模型搜索", clear)
				}
			}
			widgets.RawLabel(c, p.Name, 13, widgets.Body).MaxWidthPercent(45).TruncateMiddle()
		})
		if last != query || shown == nil {
			last = query
			shown = make([]*preferenceRow, 0, len(rows))
			for i := range rows {
				r := &rows[i]
				if query == "" || widgets.Matches(query, r.model.ID, r.model.Name, p.catalogNames[r.model.ID], r.value.name) {
					shown = append(shown, r)
				}
			}
			scroll.ScrollTo(0, ui.Start)
		}
		if len(shown) == 0 {
			widgets.Empty(c, "没有匹配的模型")
			return
		}
		width, h := c.Size()
		w := min(width, s.Width) - 110
		if len(editors) > 0 {
			w -= 36
		}
		if hasCapabilities {
			w -= 36
		}
		field := min(140, w*.25)
		widgets.Row(c, 28).Gap(8).PaddingRight(widgets.ScrollGutter).Children(func() {
			widgets.Flex(widgets.Label(c, "模型别名", 13, widgets.Body))
			if hasAPI {
				widgets.Label(c, "请求协议", 13, widgets.Body).Width(field)
			}
			widgets.Label(c, "图片输入", 13, widgets.Body).Width(field)
			if hasCapabilities {
				ui.Box(c).Width(28)
			}
			ui.Box(c).Width(28)
			if len(editors) > 0 {
				ui.Box(c).Width(28)
			}
		})
		widgets.Rule(c)
		ui.List(c.Key("model-preferences"), &scroll, len(shown), func(i int) {
			r := shown[i]
			row := c.Key(r.model.ID)
			widgets.Row(row, 58).Gap(8).Children(func() {
				widgets.Flex(ui.Column(row)).Gap(2).Children(func() {
					label := r.model.ID
					if r.value != r.saved {
						label = "• " + label
					}
					widgets.RawTip(row, widgets.RawLabel(row, label, 12, widgets.Body).TruncateMiddle(), r.model.ID)
					placeholder := widgets.Fallback(p.catalogNames[r.model.ID], r.model.ID)
					providerInput(row, "模型别名", "", &r.value.name).Placeholder(placeholder).Label(i18n.T("模型别名") + " " + r.model.ID).Height(29).FillWidth().Disabled(s.Working)
				})
				pick := func(name string, current *string, opts []widgets.NamedValue) {
					title := widgets.Fallback(widgets.NameOf(opts, *current), *current)
					widgets.PickValue(row, name, "switch", title, *current, opts, func(v string) { *current = v }).Label(i18n.T(name) + " " + r.model.ID).Width(field).Disabled(s.Working)
				}
				if hasAPI {
					pick("请求协议", &r.value.api, protocols)
				}
				pick("图片输入", &r.value.images, images)
				if hasCapabilities {
					if r.canEditCapabilities() {
						widgets.Quick(row, "Advanced", "补充模型能力", func() { active = r }).Label(i18n.T("补充模型能力") + " " + r.model.ID).Disabled(s.Working)
					} else {
						ui.Box(row).Width(28)
					}
				}
				if len(editors) > 0 {
					e := editors[0]
					e.optionParent, e.optionRow = s, r
					widgets.Action(row, i18n.T("模型操作")+" "+r.model.ID, nil).Size(28, 28).Children(func() { widgets.RawLabel(row, "•••", 11, widgets.Body) }).Disabled(s.Working || p.away[r.model.ID]).PopoverMenuButton(func(menu *ui.Menu) { e.draftOptionsMenu(menu, r.model) })
				}
				widgets.Quick(row, "refresh", "撤销模型设置", func() { r.value = r.saved }).Label(i18n.T("撤销模型设置") + " " + r.model.ID).Width(28).Disabled(s.Working || r.value == r.saved)
			})
			widgets.Rule(row)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(float32(len(shown)*59), max(100, h-245)))
	}
	return s
}
