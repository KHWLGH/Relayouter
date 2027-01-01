package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (p ProviderInfo) selectedModel(ctx context.Context, id string) (*provider.Provider, error) {
	if !p.Allowed[id] || id == "" || id == "*" {
		return nil, core.ErrChanged
	}
	return p.currentModels(ctx)
}

// SetModelID deliberately lets a new mapping displace another model.
// A one-row editor must never silently take a second model's ID.
func (p ProviderInfo) checkModelID(current, next string, mappings map[string]string) error {
	if next == current {
		return nil
	}
	if next != mappings[current] && strings.ContainsAny(next, ",，") {
		return errors.New("模型 ID 不能包含逗号")
	}
	if slices.Contains(p.picks, next) || slices.ContainsFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == next }) {
		return fmt.Errorf("该供应商已有模型 %s，请使用其他 ID", next)
	}
	for local, own := range mappings {
		if local != current && (next == local || next == own) {
			return errors.New("此 ID 已用于其他模型映射")
		}
	}
	return nil
}

func (d *Manager) modelMapping(p ProviderInfo, m widgets.Item) {
	const title = "模型 ID 映射"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		// A rename can put the model outside an automatic rule. Its row
		// must still be able to restore the original ID while unselected.
		if m.ID == "" || m.ID == "*" || !slices.ContainsFunc(p.AllModels, func(row widgets.Item) bool { return row.ID == m.ID }) {
			return nil, core.ErrChanged
		}
		live, err := p.currentModels(ctx)
		if err != nil {
			return nil, err
		}
		if !live.TakesModelIDs() {
			return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.Paragraph(c, "仅供路由决策的供应商不支持模型 ID 映射。")
			}}, nil
		}
		mappings := live.ModelIDs()
		original := widgets.Fallback(mappings[m.ID], m.ID)
		sent := provider.UpstreamName(*live, m.ID)
		value := ""
		if original != m.ID {
			value = m.ID
		}
		return &core.Sheet{
			Title: title, Submit: "保存映射",
			Body: func(c *ui.Context) {
				widgets.KeyValue(c, "供应商", p.Name)
				widgets.KeyValue(c, "原始 ID", original)
				if sent != original {
					widgets.KeyValue(c, "当前请求 ID", sent)
				}
				widgets.Input(c, "本地模型 ID", original, &value).Label(i18n.T("输入本地模型 ID"))
				widgets.KeyValue(c, "网关模型 ID", p.ID+"/"+widgets.Fallback(strings.TrimSpace(value), original))
				widgets.Paragraph(c, "Agent、路由组、网关密钥和用量记录使用本地 ID。保存后会迁移相关引用，向供应商请求时沿用原有映射。留空恢复原始 ID。")
				if len(p.patterns) != 0 {
					widgets.Paragraph(c, "现有自动匹配条件将按新 ID 重新匹配。")
				}
			},
			Apply: func(ctx context.Context) (string, error) {
				latest, err := p.currentModels(ctx)
				if err != nil {
					return "", err
				}
				if !latest.TakesModelIDs() || !maps.Equal(mappings, latest.ModelIDs()) || provider.UpstreamName(*latest, m.ID) != sent {
					return "", core.ErrChanged
				}
				input := strings.TrimSpace(value)
				next := widgets.Fallback(input, original)
				if err := p.checkModelID(m.ID, next, mappings); err != nil {
					return "", err
				}
				if wire := settings.Ref().ModelWires[p.ID+"/"+next]; next != m.ID && strings.TrimSpace(wire) != "" {
					return "", errors.New("目标 ID 已有上游请求映射，请使用其他 ID")
				}
				if err := ctx.Err(); err != nil {
					return "", err
				}
				// An empty ID is the runtime's reset operation, even when the
				// vendor's spelling would not be valid as a new local ID.
				_, _, err = provider.SetModelID(p.ID+"/"+m.ID, input)
				return next, err
			},
			Success: func(id string) {
				d.modelQuery, d.focusModels = id, true
				d.Tell("已更新模型 ID 映射")
			},
		}, ctx.Err()
	})
}

var outputKinds = []widgets.NamedValue{
	{Name: "自动识别"},
	{Value: provider.KindImage, Name: "图像生成"},
	{Value: provider.KindVideo, Name: "视频生成"},
	{Value: provider.KindSpeech, Name: "文字转语音"},
	{Value: provider.KindTranscription, Name: "语音转文字"},
}

func (d *Manager) modelKind(p ProviderInfo, m widgets.Item) {
	const title = "模型用途"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		if !live.MarksKinds() {
			return nil, core.ErrChanged
		}
		ref := p.ID + "/" + m.ID
		before := settings.Ref().ModelKinds[ref]
		kind := before
		return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", ref)
			widgets.Paragraph(c, "Magpie 根据供应商列表和模型名称自动识别。列表缺少信息时，可指定一种用途，让对应的模型选择器找到它。")
			for _, option := range outputKinds {
				b := widgets.Action(c, "用途 "+option.Name, func() { kind = option.Value }).FillWidth().Height(36).PaddingX(10)
				if kind == option.Value {
					b.Background(widgets.Shade)
				}
				b.Children(func() {
					widgets.Flex(widgets.Label(c, option.Name, 14, widgets.Ink))
					if kind == option.Value {
						widgets.Icon(c, "ok", 16, widgets.Ink)
					}
				})
			}
			widgets.Paragraph(c, "请确认供应商支持对应接口。图像生成用于出图，读取图片请单独设置「图片输入」。")
		}, Apply: func(ctx context.Context) (string, error) {
			latest, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if !latest.MarksKinds() || settings.Ref().ModelKinds[ref] != before {
				return "", core.ErrChanged
			}
			return "", provider.SetModelKind(ref, kind)
		}}, ctx.Err()
	})
}

func (d *Manager) modelImages(p ProviderInfo, m widgets.Item) {
	const title = "图片输入"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		listed := listedModelImages(live, m.ID)
		before, custom := provider.ImageOverride(p.ID, m.ID)
		mode := "自动"
		if custom {
			mode = "禁用"
			if before {
				mode = "允许"
			}
		}
		return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", m.ID)
			widgets.KeyValue(c, "供应商列表", listed)
			widgets.Choice(c, "向 Agent 声明图片输入能力", &mode, []string{"自动", "允许", "禁用"})
			widgets.Paragraph(c, "自动跟随模型列表。设置为允许前，请确认上游支持图片输入。")
		}, Apply: func(ctx context.Context) (string, error) {
			latest, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if value, ok := provider.ImageOverride(p.ID, m.ID); value != before || ok != custom || listedModelImages(latest, m.ID) != listed {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			var override *bool
			if mode != "自动" {
				allowed := mode == "允许"
				override = &allowed
			}
			return "", provider.SetModelImage(p.ID+"/"+m.ID, override)
		}}, ctx.Err()
	})
}

func listedModelImages(live *provider.Provider, id string) string {
	if known := provider.ListedImageInput(live, id); known != nil {
		return widgets.EnabledText(*known)
	}
	return "未声明"
}

func modelLevels(live *provider.Provider, id string) ([]string, bool) {
	if known := live.Known(id); len(known) != 0 {
		return known, true
	}
	return live.HandLevels(id), false
}

func (d *Manager) modelReasoning(p ProviderInfo, m widgets.Item) {
	const title = "推理等级"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		cfg := settings.Ref()
		before, off := cfg.ModelEfforts[ref], cfg.ModelReasonless[ref]
		levels, known := modelLevels(live, m.ID)
		kept := modelIDSet(before)
		mode := "自动"
		if off {
			mode = "禁用"
		} else if len(before) != 0 {
			mode = "自选"
		}
		initial, original := mode, maps.Clone(kept)
		return &core.Sheet{Back: true, Title: title, Saved: "已更新推理等级", Dirty: func() bool {
			return mode != initial || mode == "自选" && slices.ContainsFunc(levels, func(level string) bool { return kept[level] != original[level] })
		}, Validate: func() string {
			if mode == "自选" && !slices.ContainsFunc(levels, func(level string) bool { return kept[level] }) {
				return "请至少选择一个推理等级，或改为自动或禁用"
			}
			return ""
		}, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", m.ID)
			widgets.Choice(c, "推理等级", &mode, []string{"自动", "自选", "禁用"})
			if by := cfg.ModelEffortDeciders[ref]; by != "" {
				widgets.KeyValue(c, "推理决策模型", by)
				if mode == "禁用" {
					providerHint(c, "禁用推理会保留按轮决策配置。如需停止额外的决策请求，请在「按轮选择推理强度」中恢复跟随客户端。")
				}
			}
			switch mode {
			case "禁用":
				widgets.Paragraph(c, "网关将省略推理参数，Agent 也会隐藏推理等级。")
			case "自选":
				if !known {
					widgets.Paragraph(c, "模型列表未声明等级，请只选择上游支持的等级。")
				}
				for _, level := range levels {
					on := kept[level]
					ui.Checkbox(c.Key(level), &on, level).Height(35).Label(i18n.T("推理等级") + " " + level).OnChange(func() { kept[level] = on })
				}
			default:
				if known {
					widgets.Paragraph(c, "跟随模型提供的等级  "+strings.Join(levels, "、"))
				} else {
					widgets.Paragraph(c, "模型列表未声明推理等级，可按上游支持的等级自选。")
				}
			}
		}, Apply: func(ctx context.Context) (string, error) {
			latest, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			now := settings.Ref()
			current, listed := modelLevels(latest, m.ID)
			if listed != known || !slices.Equal(current, levels) || off != now.ModelReasonless[ref] || !slices.Equal(before, now.ModelEfforts[ref]) {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if mode == "禁用" {
				return "", provider.SetModelReasonless(ref, true)
			}
			var selected []string
			if mode == "自选" {
				for _, level := range levels {
					if kept[level] {
						selected = append(selected, level)
					}
				}
				if len(selected) == 0 {
					return "", errors.New("请至少选择一个推理等级，或改为自动或禁用")
				}
			}
			// The runtime clears Reasonless in the same save, even on reset.
			return "", provider.SetModelEfforts(ref, selected)
		}}, ctx.Err()
	})
}
