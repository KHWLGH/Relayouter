package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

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
	if next != mappings[current] && (strings.HasPrefix(next, "-") || strings.Contains(next, "*") || provider.IsGroupRef(next) ||
		strings.IndexFunc(next, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0) {
		return errors.New("请填写有效的本地模型 ID")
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
	d.openModelMapping(p, m, false)
}

func (d *Manager) openModelMapping(p ProviderInfo, m widgets.Item, restore bool) {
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
		moves, err := modelAgentMoves(ctx, p.ID+"/"+m.ID)
		if err != nil {
			return nil, err
		}
		var clients []string
		for _, move := range moves {
			if !slices.Contains(clients, move.name) {
				clients = append(clients, move.name)
			}
		}
		original := widgets.Fallback(mappings[m.ID], m.ID)
		sent := provider.UpstreamName(*live, m.ID)
		value := ""
		if original != m.ID && !restore {
			value = m.ID
		}
		var partial bool
		return &core.Sheet{
			Title: title, Submit: "保存映射", Dirty: func() bool { return widgets.Fallback(strings.TrimSpace(value), original) != m.ID },
			Body: func(c *ui.Context) {
				widgets.KeyValue(c, "供应商", p.Name)
				widgets.KeyValue(c, "原始 ID", original)
				if sent != original {
					widgets.KeyValue(c, "当前请求 ID", sent)
				}
				widgets.Input(c, "本地模型 ID", original, &value).Label(i18n.T("输入本地模型 ID"))
				widgets.KeyValue(c, "网关模型 ID", p.ID+"/"+widgets.Fallback(strings.TrimSpace(value), original))
				if len(clients) > 0 {
					widgets.KeyValue(c, "将同步的 Agent", strings.Join(clients, "、"))
				}
				widgets.Paragraph(c, "保存后会迁移模型设置、自选、收藏和路由引用。其他设备及未接入的客户端需手动更新。留空恢复原始 ID。")
				if len(p.patterns) != 0 {
					widgets.Paragraph(c, "现有自动匹配条件将按新 ID 重新匹配。")
				}
			},
			Apply: func(ctx context.Context) (string, error) {
				input := strings.TrimSpace(value)
				next := widgets.Fallback(input, original)
				if err := p.checkModelID(m.ID, next, mappings); err != nil {
					return "", err
				}
				changed, err := p.renameModel(ctx, m.ID, input, next, sent, mappings, moves...)
				if err != nil && !changed {
					return "", err
				}
				// A post-save hook may fail after Magpie has committed the
				// mapping. Refresh the editor and report the incomplete move.
				partial = err != nil
				return next, nil
			},
			Success: func(id string) {
				d.modelQuery, d.focusModels = id, true
				if partial {
					d.ReportError(errors.New(i18n.T("模型 ID 已更改，但部分引用未能迁移。请核对 Agent 当前模型、模型列表、路由组和网关密钥。")))
					return
				}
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

func modelLevels(live *provider.Provider, id string) ([]string, bool) {
	if known := live.Known(id); len(known) != 0 {
		return known, true
	}
	return live.HandLevels(id), false
}

// The agent-facing subset (ModelEfforts) never replaces the model's
// capabilities (ModelEffortOverrides) or its per-turn decision model.
func reasoningSheet(id string, levels []string, known bool, before []string, off bool, by string) (*core.Sheet, func() (bool, []string, error)) {
	kept := modelIDSet(before)
	mode := "自动"
	if off {
		mode = "禁用"
	} else if len(before) != 0 {
		mode = "自选"
	}
	initial, original := mode, maps.Clone(kept)
	s := &core.Sheet{Back: true, Title: "推理等级", Saved: "已更新推理等级", Dirty: func() bool {
		return mode != initial || mode == "自选" && slices.ContainsFunc(levels, func(level string) bool { return kept[level] != original[level] })
	}, Validate: func() string {
		if mode == "自选" && !slices.ContainsFunc(levels, func(level string) bool { return kept[level] }) {
			return "请至少选择一个推理等级，或改为自动或禁用"
		}
		return ""
	}, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "模型", id)
		widgets.Choice(c, "推理等级", &mode, []string{"自动", "自选", "禁用"})
		providerHint(c, "这里选择提供给 Agent 的推理等级。要调整模型支持的等级，请打开「补充模型能力」。")
		if by != "" {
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
	}}
	return s, func() (bool, []string, error) {
		if issue := s.Validate(); issue != "" {
			return false, nil, errors.New(issue)
		}
		var selected []string
		if mode == "自选" {
			for _, level := range levels {
				if kept[level] {
					selected = append(selected, level)
				}
			}
			// Magpie stores every known level as automatic. For a model
			// with no known list, even a full hand-picked list is explicit.
			if known && len(selected) == len(levels) {
				selected = nil
			}
		}
		return mode == "禁用", selected, nil
	}
}

func (d *Manager) modelReasoning(p ProviderInfo, m widgets.Item) {
	const title = "推理等级"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, err
		}
		before, off := cfg.ModelEfforts[ref], cfg.ModelReasonless[ref]
		levels, known := modelLevels(live, m.ID)

		s, resolve := reasoningSheet(m.ID, levels, known, before, off, cfg.ModelEffortDeciders[ref])
		s.Apply = func(ctx context.Context) (string, error) {
			latest, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			now, err := settings.RefChecked()
			if err != nil {
				return "", err
			}
			current, listed := modelLevels(latest, m.ID)
			if listed != known || !slices.Equal(current, levels) || off != now.ModelReasonless[ref] || !slices.Equal(before, now.ModelEfforts[ref]) {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			disabled, selected, err := resolve()
			if err != nil {
				return "", err
			}
			if disabled {
				return "", provider.SetModelReasonless(ref, true)
			}
			return "", provider.SetModelEfforts(ref, selected)
		}
		return s, ctx.Err()
	})
}
