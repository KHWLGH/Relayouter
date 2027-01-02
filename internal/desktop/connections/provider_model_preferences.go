package connections

import (
	"context"
	"errors"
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

type modelOverrides struct {
	name, api, images string
}

func readOverrides(cfg *settings.Settings, ref string) modelOverrides {
	v := modelOverrides{name: cfg.ModelNames[ref], api: cfg.ModelAPIs[ref]}
	if images, set := cfg.ModelImages[ref]; set {
		v.images = "off"
		if images {
			v.images = "on"
		}
	}
	return v
}

type preferenceRow struct {
	model          widgets.Item
	initial, value modelOverrides
}

// Submit only the fields the user edited. Magpie's other per-model settings,
// such as prices, effort, proxy and request headers, must stay untouched.
func (r preferenceRow) change() provider.ModelPref {
	var change provider.ModelPref
	if r.value.name != r.initial.name {
		change.Name = &r.value.name
	}
	if r.value.api != r.initial.api {
		change.API = &r.value.api
	}
	if r.value.images != r.initial.images {
		if r.value.images == "" {
			change.OwnImages = true
		} else {
			change.Images = new(r.value.images == "on")
		}
	}
	return change
}

func (d *Manager) editModelPreferences(p ProviderInfo, id string) {
	d.Host.Prepare("模型设置", func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.currentModels(ctx)
		if err != nil {
			return nil, err
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, err
		}
		options := modelProtocolOptions(live)
		items := p.Models
		if id != "" {
			i := slices.IndexFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == id })
			if i < 0 {
				return nil, core.ErrChanged
			}
			items = p.AllModels[i : i+1]
		}
		rows := make([]preferenceRow, 0, len(items))
		for _, m := range items {
			if m.ID == "" || m.ID == "*" || p.away[m.ID] {
				continue
			}
			v := readOverrides(cfg, p.ID+"/"+m.ID)
			rows = append(rows, preferenceRow{m, v, v})
		}
		if len(rows) == 0 {
			return nil, core.ErrChanged
		}
		return modelPreferenceSheet(p, rows, options), ctx.Err()
	})
}

func modelPreferenceSheet(p ProviderInfo, rows []preferenceRow, protocols []widgets.NamedValue) *core.Sheet {
	images := []widgets.NamedValue{{Name: "自动"}, {Name: "允许", Value: "on"}, {Name: "禁用", Value: "off"}}
	s := &core.Sheet{Title: "模型设置", Width: 650, Submit: "保存"}
	s.Dirty = func() bool {
		return slices.ContainsFunc(rows, func(r preferenceRow) bool { return r.value != r.initial })
	}
	s.Validate = func() string {
		for _, r := range rows {
			if r.value.name != r.initial.name && utf8.RuneCountInString(strings.TrimSpace(r.value.name)) > 80 {
				return i18n.F("模型 %s 的别名不能超过 80 个字符", r.model.ID)
			}
		}
		return ""
	}
	hasAPI := len(protocols) > 1 || slices.ContainsFunc(rows, func(r preferenceRow) bool { return r.initial.api != "" })
	var query, last string
	var shown []*preferenceRow
	var scroll ui.ListState
	s.Body = func(c *ui.Context) {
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
		w := min(width, s.Width) - 76
		field := min(140, w*.25)
		widgets.Row(c, 28).Gap(8).PaddingRight(widgets.ScrollGutter).Children(func() {
			widgets.Flex(widgets.Label(c, "模型别名", 13, widgets.Body))
			if hasAPI {
				widgets.Label(c, "请求协议", 13, widgets.Body).Width(field)
			}
			widgets.Label(c, "图片输入", 13, widgets.Body).Width(field)
		})
		widgets.Rule(c)
		ui.List(c.Key("model-preferences"), &scroll, len(shown), func(i int) {
			r := shown[i]
			row := c.Key(r.model.ID)
			widgets.Row(row, 58).Gap(8).Children(func() {
				widgets.Flex(ui.Column(row)).Gap(2).Children(func() {
					widgets.RawTip(row, widgets.RawLabel(row, r.model.ID, 12, widgets.Body).TruncateMiddle(), r.model.ID)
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
			})
			widgets.Rule(row)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(float32(len(shown)*59), max(100, h-245)))
	}
	s.Apply = func(ctx context.Context) (string, error) {
		keySettingsMu.Lock()
		defer keySettingsMu.Unlock()
		if problem := s.Validate(); problem != "" {
			return "", errors.New(problem)
		}
		live, err := p.currentModels(ctx)
		if err != nil {
			return "", err
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return "", err
		}
		edits := map[string]provider.ModelPref{}
		for _, r := range rows {
			if r.value == r.initial {
				continue
			}
			id := r.model.ID
			if readOverrides(cfg, p.ID+"/"+id) != r.initial || !provider.ServesModel(*live, id) {
				return "", core.ErrChanged
			}
			edits[id] = r.change()
		}
		if len(edits) == 0 || ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", provider.SetModelPrefs(p.ID, edits)
	}
	return s
}
