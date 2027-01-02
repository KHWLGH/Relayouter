package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Follow Magpie's setModelSame and CleanUpstream without writing settings.
// Normalize only edited fields, leaving old associations untouched when a
// user changes another setting or the provider URL has changed.
func cleanAssociation(p *provider.Provider, id string, before, after modelOverrides) (modelOverrides, error) {
	if before.sameAs != after.sameAs {
		same := strings.TrimSpace(after.sameAs)
		if utf8.RuneCountInString(same) > 80 {
			return after, errors.New("同款模型 ID 不能超过 80 个字符")
		}
		if same != "" && provider.Slug(catalog.SameModel(same)) == "" {
			return after, errors.New("请输入有效的同款模型 ID")
		}
		if catalog.SameModel(same) == catalog.SameModel(id) {
			same = ""
		}
		after.sameAs = same
	}
	if before.upstream != after.upstream {
		slug, err := provider.CleanUpstream(after.upstream)
		if err != nil {
			return after, errors.New("请输入有效的 OpenRouter 上游标识，例如 deepinfra/fp4")
		}
		if slug != "" && (p == nil || !p.PicksUpstream()) {
			return after, errors.New("仅使用 openrouter.ai 的供应商可以指定上游")
		}
		after.upstream = slug
	}
	return after, nil
}

// preferencePatch checks availability against the proposed provider and
// its staged list, including newly fetched and manually entered models.
func validateAssociation(p *provider.Provider, id string, before, after modelOverrides) error {
	clean, err := cleanAssociation(p, id, before, after)
	if err != nil {
		return err
	}
	if clean != after {
		return core.ErrChanged
	}
	return nil
}

// The local models.dev list has one row per canonical model. Prefer a
// source with known pricing, then one with a known context window.
func associationModels(ctx context.Context) ([]widgets.ModelOption, error) {
	best := make(map[string]catalog.Model)
	score := func(m catalog.Model) int {
		n := 0
		if m.Price != nil {
			n += 2
		}
		if m.Context > 0 {
			n++
		}
		return n
	}
	for _, pid := range catalog.Providers() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, m := range catalog.ProviderPassing(pid) {
			key := catalog.SameModel(m.ID)
			if key == "" {
				continue
			}
			if old, ok := best[key]; !ok || score(m) > score(old) {
				best[key] = m
			}
		}
	}
	rows := make([]widgets.ModelOption, 0, len(best))
	for _, m := range best {
		maker := catalog.ProviderName(m.Provider)
		row := widgets.ModelOption{Value: m.ID, Name: m.ID, Source: maker, Info: m.Name, Keywords: maker + " " + m.Name}
		if m.Context > 0 {
			row.Badge = widgets.ShortNum(m.Context)
		}
		if m.Price != nil {
			row.Info += "\n" + associationPrice(m.Price.Input, m.Price.Output)
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b widgets.ModelOption) int {
		if n := strings.Compare(strings.ToLower(a.Value), strings.ToLower(b.Value)); n != 0 {
			return n
		}
		return strings.Compare(a.Value, b.Value)
	})
	return rows, nil
}

func associationPrice(input, output float64) string {
	return i18n.F("每百万词元的输入价和输出价为 %s 和 %s", fmt.Sprintf("$%.4g", input), fmt.Sprintf("$%.4g", output))
}

func associationUpstreams(list []provider.Upstream, current string) []widgets.ModelOption {
	rows := []widgets.ModelOption{{Name: i18n.T("由 OpenRouter 选择"), Reset: true}}
	seen := map[string]bool{"": true}
	for _, u := range list {
		slug, err := provider.CleanUpstream(u.Slug)
		if err != nil || seen[slug] {
			continue
		}
		seen[slug] = true
		row := widgets.ModelOption{Value: slug, Name: widgets.Fallback(u.Name, slug), Source: slug, Info: u.Quant}
		if u.Context > 0 {
			row.Badge = widgets.ShortNum(u.Context)
		}
		if u.Input != 0 || u.Output != 0 {
			row.Info = strings.TrimSpace(row.Info + "\n" + associationPrice(u.Input, u.Output))
		}
		rows = append(rows, row)
	}
	if !seen[current] {
		rows = append(rows, widgets.ModelOption{Value: current, Name: current, Source: i18n.T("当前值")})
	}
	return rows
}

func (e modelEditor) editAssociation(id string) {
	e.draftOption(id, "模型关联", func(live *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		return e.associationSheet(live, row), func() error {
			clean, err := cleanAssociation(live, id, row.initial, row.value)
			if err == nil {
				row.value = clean
			}
			return err
		}, nil
	})
}

type associationOptions struct {
	data    core.Dataset[[]widgets.ModelOption]
	picker  widgets.ModelPicker
	pending bool
}

// Read lists only on demand. A failed read must not move the input, lose a
// saved slug, or prevent the user from explicitly clearing a stale entry.
func (o *associationOptions) field(c *ui.Context, runtime *core.Runtime, name, hint, button string, value *string, read func(context.Context) ([]widgets.ModelOption, error)) {
	widgets.Heading(c, name).MarginTop(8)
	widgets.Row(c, 38).Gap(6).Children(func() {
		widgets.Flex(widgets.SearchField(c, name, value, hint)).Label(i18n.T(name))
		if *value != "" {
			widgets.Quick(c, "close", "清除", func() { *value = "" })
		}
		b := widgets.Button(c, button, false, func() {
			if o.picker.Open {
				o.picker.Open = false
				return
			}
			o.pending = true
			if o.data.Data != nil {
				return
			}
			core.LoadData(runtime, &o.data, false, func(ctx context.Context) (*[]widgets.ModelOption, error) {
				rows, err := read(ctx)
				if err != nil {
					return nil, err
				}
				if len(rows) == 0 {
					return nil, errors.New("本地目录为空，请手动填写模型 ID")
				}
				return &rows, nil
			})
		}).Disabled(o.data.Busy)
		if o.pending && !o.data.Busy {
			o.pending = false
			if rows := o.data.Data; rows != nil {
				o.picker = widgets.ModelPicker{Open: true, Focus: true}
				o.picker.Bind(*rows, *value)
			}
		}
		if o.picker.Open {
			o.picker.Popup(c, b, widgets.ModelView{Name: name, Current: *value, Choose: func(i int) {
				*value = o.picker.Rows[i].Value
			}}, nil)
		}
	})
	if o.data.Busy {
		widgets.Label(c, "正在读取…", 12, widgets.Body)
	}
	if o.data.Issue != "" {
		widgets.Paragraph(c, o.data.Issue)
	}
}

func (e modelEditor) associationSheet(p *provider.Provider, row *preferenceRow) *core.Sheet {
	id := row.model.ID
	var same, upstream associationOptions
	s := &core.Sheet{Title: "模型关联", Width: 560, Submit: "应用到草稿", Back: true, Transient: true}
	s.Dirty = func() bool { return row.initial != row.value }
	s.Validate = func() string {
		_, err := cleanAssociation(p, id, row.initial, row.value)
		if err != nil {
			return err.Error()
		}
		return ""
	}
	s.Dismiss = func() { core.DiscardData(&same.data); core.DiscardData(&upstream.data) }
	s.Body = func(c *ui.Context) {
		widgets.RawTip(c, widgets.RawLabel(c, id, 14, widgets.Ink).FillWidth().TruncateMiddle(), id)
		same.field(c, e.Runtime, "同款模型", id, "从目录选择", &row.value.sameAs, associationModels)
		widgets.Paragraph(c, "同款模型会合并到同一个自动路由组。缺少上下文、输出上限、推理、图片或价格信息时，使用关联模型的数据。留空则使用原 ID。")
		if p.PicksUpstream() {
			widgets.Rule(c)
			chosen := row.value.upstream
			upstream.field(c, e.Runtime, "OpenRouter 上游", "由 OpenRouter 选择", "读取上游", &row.value.upstream, func(ctx context.Context) ([]widgets.ModelOption, error) {
				list, err := p.OpenRouterEndpoints(ctx, id)
				if err != nil {
					return nil, errors.New("无法读取 OpenRouter 上游，请重试或手动填写标识。")
				}
				return associationUpstreams(list, chosen), nil
			})
			widgets.Paragraph(c, "读取上游会向 OpenRouter 发送模型 ID，不发送密钥。指定上游后，OpenRouter 不会自动改用其他上游。留空恢复自动选择。")
		} else if row.initial.upstream != "" {
			widgets.Row(c, 38).Gap(6).Children(func() {
				widgets.Label(c, "OpenRouter 上游", 13, widgets.Body)
				widgets.Flex(widgets.RawLabel(c, row.value.upstream, 13, widgets.Ink)).TruncateMiddle()
				widgets.Button(c, "清除", false, func() { row.value.upstream = "" }).Disabled(row.value.upstream == "")
			})
		}
	}
	return s
}
