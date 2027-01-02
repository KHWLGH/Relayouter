package connections

import (
	"context"
	"encoding/json"
	"errors"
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

var modelSpeeds = []widgets.NamedValue{
	{Name: "标准"}, {Value: "priority", Name: "Fast"}, {Value: "ultrafast", Name: "Ultrafast"},
}

func parameterEditor(title string) draftOptionBuilder {
	return func(live *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		id := row.model.ID
		ref := live.ID + "/" + id
		if live.ID == "" {
			ref = id
		}
		switch title {
		case "模型请求头":
			if live.Account != nil {
				return nil, nil, core.ErrChanged
			}
			var before map[string]string
			if row.value.headers != "" {
				if err := json.Unmarshal([]byte(row.value.headers), &before); err != nil {
					return nil, nil, err
				}
			}
			// Reuse the provider editor's masked fields and validation. Bind
			// only model headers, never the provider's other request options.
			snapshot := *live
			snapshot.Headers = before
			editor := providerEditor{before: &snapshot}
			for _, name := range slices.Sorted(maps.Keys(before)) {
				editor.options.headers = append(editor.options.headers, &providerParam{name: name, saved: true})
			}
			return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.KeyValue(c, "模型", ref)
				widgets.Paragraph(c, "仅此模型使用，同名项覆盖供应商请求头。移除后恢复供应商设置。")
				editor.params(c, "模型请求头", "头名称", "请求头值", &editor.options.headers, nil)
			}}, func() error {
				draft := provider.Provider{Headers: before}
				if err := editor.options.applyRequest(&draft); err != nil {
					return err
				}
				if len(draft.Headers) > 32 {
					return errors.New("每个模型最多可设置 32 个请求头")
				}

				row.value.headers = ""
				if len(draft.Headers) > 0 {
					row.value.headers = optionJSON(draft.Headers)
				}
				return nil
			}, nil
		case "服务速度":
			before := row.value.tier
			choice := before
			options := modelSpeeds[:1]
			if provider.CanFast(*live, id) {
				options = modelSpeeds[:2]
				if provider.CanUltra(*live, id) {
					options = modelSpeeds
				}
			}
			sheet := &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.KeyValue(c, "模型", ref)
				if len(options) == 1 && before == "" {
					widgets.Paragraph(c, "此模型当前仅支持标准速度。")
					return
				}
				if !slices.ContainsFunc(options, func(o widgets.NamedValue) bool { return o.Value == before }) {
					widgets.Paragraph(c, "此前的 "+widgets.NameOf(modelSpeeds, before)+" 已不可选，可恢复标准速度。")
				}
				widgets.ChoiceBar(c, title, choice, options, false, func(next string) { choice = next })
				widgets.Paragraph(c, "Agent 未单独选择速度时使用此设置，路由组按组内配置请求。加速可能产生额外费用。")
			}}
			if len(options) > 1 || before != "" {

				return sheet, func() error { row.value.tier = choice; return nil }, nil
			}
			return sheet, nil, nil
		default:
			note := title == "模型备注"
			if live.DecideOnly() {
				return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
					widgets.Paragraph(c, "仅供路由决策的模型没有此选项。")
				}}, nil, nil
			}
			before := row.value.prompt
			if note {
				before = row.value.note
			}
			value := before
			return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.KeyValue(c, "模型", ref)
				if note {
					widgets.Input(c, "模型备注", "留空移除备注", &value).Label(i18n.T("编辑模型备注"))
					widgets.Paragraph(c, "仅在 Claude Desktop 模型菜单中显示，最多 160 字。")
					return
				}
				widgets.Area(c, "追加到 Agent 系统提示词之后", &value, 148)
				widgets.Paragraph(c, "所有 Agent 请求此模型时都会追加这段文字。留空移除，最多 64 KB。")
			}}, func() error {
				text := strings.TrimSpace(value)
				if note {
					text = strings.Join(strings.Fields(text), " ")
					if utf8.RuneCountInString(text) > 160 {
						return errors.New("模型备注最多 160 字")
					}
				} else if len(text) > 64<<10 || strings.ContainsRune(text, 0) {
					return errors.New("请将系统提示词限制在 64 KB 以内，并移除空字符")
				}

				if note {
					row.value.note = text
				} else {
					row.value.prompt = text
				}
				return nil
			}, nil
		}
	}
}

// Keep direct editors for callers outside the provider's model workspace.
// Both entry points use the same controls and validation.
func (d *Manager) directParameter(p ProviderInfo, m widgets.Item, title string) {
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, err
		}
		rows := preferenceRows(p, cfg, m.ID)
		if len(rows) != 1 {
			return nil, core.ErrChanged
		}
		row := &rows[0]
		sheet, apply, err := parameterEditor(title)(live, cfg, row)
		if err != nil || apply == nil {
			return sheet, err
		}
		sheet.Apply = func(ctx context.Context) (string, error) {
			current, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			now := readOverrides(settings.Ref(), p.ID+"/"+m.ID)
			if title == "系统提示词" && now.prompt != row.saved.prompt || title == "模型请求头" && now.headers != row.saved.headers ||
				title == "服务速度" && now.tier != row.saved.tier || title == "模型备注" && now.note != row.saved.note {
				return "", core.ErrChanged
			}
			if err := apply(); err != nil {
				return "", err
			}
			edit := preferenceChange{row.saved, row.value}
			if err := edit.validateOptions(current, m.ID); err != nil {
				return "", err
			}
			patch := modelPreferencePatch{p.ID + "/" + m.ID: edit}
			return "", patch.save(func() error { return ctx.Err() })
		}
		return sheet, ctx.Err()
	})
}
func (d *Manager) modelText(p ProviderInfo, m widgets.Item, note bool) {
	title := "系统提示词"
	if note {
		title = "模型备注"
	}
	d.directParameter(p, m, title)
}
func (d *Manager) modelSpeed(p ProviderInfo, m widgets.Item) { d.directParameter(p, m, "服务速度") }
func (d *Manager) modelHeaders(p ProviderInfo, m widgets.Item) {
	d.directParameter(p, m, "模型请求头")
}
