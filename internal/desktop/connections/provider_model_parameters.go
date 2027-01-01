package connections

import (
	"context"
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

func (d *Manager) modelText(p ProviderInfo, m widgets.Item, note bool) {
	title, read, save := "系统提示词", provider.ModelSystemPrompt, provider.SetModelSystemPrompt
	if note {
		title, read, save = "模型备注", provider.ModelNote, provider.SetModelNote
	}
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		if live.DecideOnly() {
			return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.Paragraph(c, "仅供路由决策的模型没有此选项。")
			}}, nil
		}
		before := read(p.ID, m.ID)
		value := before
		return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", p.ID+"/"+m.ID)
			if note {
				widgets.Input(c, "模型备注", "留空移除备注", &value).Label(i18n.T("编辑模型备注"))
				widgets.Paragraph(c, "仅在 Claude Desktop 模型菜单中显示，最多 160 字。")
				return
			}
			widgets.Area(c, "追加到 Agent 系统提示词之后", &value, 148)
			widgets.Paragraph(c, "所有 Agent 请求此模型时都会追加这段文字。留空移除，最多 64 KB。")
		}, Apply: func(ctx context.Context) (string, error) {
			current, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if current.DecideOnly() || read(p.ID, m.ID) != before {
				return "", core.ErrChanged
			}
			text := strings.TrimSpace(value)
			if note {
				text = strings.Join(strings.Fields(text), " ")
				if utf8.RuneCountInString(text) > 160 {
					return "", errors.New("模型备注最多 160 字")
				}
			} else if len(text) > 64<<10 || strings.ContainsRune(text, 0) {
				return "", errors.New("请将系统提示词限制在 64 KB 以内，并移除空字符")
			}
			return "", save(p.ID+"/"+m.ID, text)
		}}, ctx.Err()
	})
}

var modelSpeeds = []widgets.NamedValue{
	{Name: "标准"}, {Value: "priority", Name: "Fast"}, {Value: "ultrafast", Name: "Ultrafast"},
}

func (d *Manager) modelSpeed(p ProviderInfo, m widgets.Item) {
	const title = "服务速度"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		before := provider.ModelTier(p.ID, m.ID)
		choice := before
		options := modelSpeeds[:1]
		if provider.CanFast(*live, m.ID) {
			options = modelSpeeds[:2]
			if provider.CanUltra(*live, m.ID) {
				options = modelSpeeds
			}
		}
		sheet := &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", p.ID+"/"+m.ID)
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
			sheet.Apply = func(ctx context.Context) (string, error) {
				current, err := p.selectedModel(ctx, m.ID)
				if err != nil {
					return "", err
				}
				if provider.ModelTier(p.ID, m.ID) != before || choice != "" && !provider.CanFast(*current, m.ID) ||
					choice == "ultrafast" && !provider.CanUltra(*current, m.ID) {
					return "", core.ErrChanged
				}
				return "", provider.SetModelTier(p.ID+"/"+m.ID, choice)
			}
		}
		return sheet, ctx.Err()
	})
}

func (d *Manager) modelHeaders(p ProviderInfo, m widgets.Item) {
	const title = "模型请求头"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		if live.Account != nil {
			return nil, core.ErrChanged
		}
		ref := p.ID + "/" + m.ID
		before := settings.Ref().ModelHeaders[ref]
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
		}, Apply: func(ctx context.Context) (string, error) {
			draft := provider.Provider{Headers: before}
			if err := editor.options.applyRequest(&draft); err != nil {
				return "", err
			}
			if len(draft.Headers) > 32 {
				return "", errors.New("每个模型最多可设置 32 个请求头")
			}
			current, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if current.Account != nil || !maps.Equal(before, settings.Ref().ModelHeaders[ref]) {
				return "", core.ErrChanged
			}
			return "", provider.SetModelHeaders(ref, draft.Headers)
		}}, ctx.Err()
	})
}
