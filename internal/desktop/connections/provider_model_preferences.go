package connections

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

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
	limits                [2]modelLimitInput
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
	width := float32(720)
	if len(rows) > 1 {
		width = 920
	}
	s := &core.Sheet{Title: "模型设置", Width: width, Submit: "应用到草稿", Back: true, Transient: true}
	s.Dirty = func() bool {
		for i := range rows {
			if r := &rows[i]; r.value != r.initial || r.invalidLimit() != "" {
				return true
			}
		}
		return false
	}
	s.Validate = func() string {
		for i := range rows {
			r := &rows[i]
			if field := r.invalidLimit(); field != "" {
				return r.model.ID + " · " + i18n.T(field) + " · " + i18n.T("请填写正数或留空恢复默认")
			}
			if r.value.levels != r.saved.levels && slices.Contains(strings.Split(r.value.levels, ","), provider.PersistentEffort) && !slices.Contains(r.supportedLevels(), provider.PersistentEffort) {
				return i18n.F("模型 %s 需要使用 Responses 协议才能启用「持续」", r.model.ID)
			}
			if r.value.name != r.initial.name && utf8.RuneCountInString(strings.Join(strings.Fields(r.value.name), " ")) > 80 {
				return i18n.F("模型 %s 的别名不能超过 80 个字符", r.model.ID)
			}
		}
		return ""
	}
	view := &modelPreferenceView{sheet: s, info: p, rows: rows, protocols: protocols}
	if len(editors) != 0 {
		view.editor = &editors[0]
	}
	s.Body = view.body
	return s
}
