package connections

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (edit preferenceChange) checkEffortRevision(p *provider.Provider, id string) error {
	a, b := edit.before, edit.after
	if a.decider != b.decider && b.decider != "" {
		if !slices.ContainsFunc(classifierChoices(""), func(o widgets.NamedValue) bool { return o.Value == b.decider }) {
			return core.ErrChanged
		}
		if model, own := strings.CutPrefix(b.decider, p.ID+"/"); own && !provider.ServesModel(*p, model) && !p.DecidesModel(model) {
			return core.ErrChanged
		}
	}
	// Only validate an edited subset. An unrelated preference must not
	// erase levels a temporarily unavailable vendor no longer advertises.
	if a.efforts != b.efforts && b.efforts != "" {
		allowed := provider.Levels
		if b.levels != "" {
			allowed = strings.Split(b.levels, ",")
		} else if p.SetsPersistent() && (b.api == "" || b.api == string(provider.Responses)) {
			allowed = append(slices.Clone(allowed), provider.PersistentEffort)
		}
		for _, level := range strings.Split(b.efforts, ",") {
			if b.off || !slices.Contains(allowed, level) {
				return core.ErrChanged
			}
		}
	}
	return nil
}

func effortUnavailable(p *provider.Provider, model string, cfg *settings.Settings) string {
	return unavailableDecision(p, model, cfg.ModelReasonless[p.ID+"/"+model])
}

func unavailableDecision(p *provider.Provider, model string, off bool) string {
	if off {
		return "当前模型已禁用推理。请先在「推理等级」中启用推理。"
	}
	if p.DecideOnly() || provider.MakesOnly(*p, model, nil) != "" || provider.ServesOnly(*p, model, false) != "" {
		return "按轮选择推理强度仅适用于对话模型。"
	}
	return ""
}

func decisionSheet(ref, before, blocked string) (*core.Sheet, func() (string, error), error) {
	if blocked != "" && before == "" {
		return nil, nil, errors.New(blocked)
	}
	options := []widgets.NamedValue{{Name: "跟随客户端"}}
	if blocked == "" {
		options = append(options, classifierChoices("")...)
	}
	names := make(map[string]string, len(options))
	for _, option := range options {
		names[option.Value] = option.Name
	}
	chosen := before
	validate := func() string {
		if chosen != "" && names[chosen] == "" {
			return "请更换决策模型，或恢复跟随客户端。"
		}
		return ""
	}
	s := &core.Sheet{Title: "按轮选择推理强度", Back: true, Saved: "已更新推理强度选择方式", Validate: validate, Dirty: func() bool { return chosen != before }, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "当前模型", ref)
		widgets.Rule(c)
		providerHint(c, "客户端直接请求此模型并启用推理时，决策模型为每轮对话选择强度，回答仍由当前模型生成。通过路由组发起的请求沿用组内设置。")
		if blocked != "" {
			widgets.Paragraph(c, blocked)
		} else {
			widgets.Label(c, "决策模型或路由组", 14, widgets.Ink).FontWeight(600).MarginTop(14)
			widgets.PickModel(c, "推理决策模型", "model", widgets.Fallback(names[chosen], "原选择已不可用"), chosen, options, func(v string) { chosen = v }).FillWidth().MarginTop(6)
		}
		if chosen != "" {
			widgets.KeyValue(c, "当前选择", chosen)
			widgets.Paragraph(c, "对话内容会发送给所选模型或路由组，可能额外计费。决策失败时跟随客户端的推理设置。")
			widgets.Button(c, "恢复跟随客户端", false, func() { chosen = "" }).MarginTop(10)
		} else {
			providerHint(c, "跟随客户端时不发起额外的推理决策请求。")
		}
	}}
	return s, func() (string, error) {
		if issue := validate(); issue != "" {
			return "", errors.New(issue)
		}
		if chosen != "" {
			found := false
			for _, option := range classifierChoices("") {
				if option.Value == chosen && option.Name == names[chosen] {
					found = true
					break
				}
			}
			if !found {
				return "", core.ErrChanged
			}
		}

		return chosen, nil
	}, nil
}

func (e modelEditor) editDraftEffort(id string, decision bool) {
	title := "推理等级"
	if decision {
		title = "按轮选择推理强度"
	}
	e.draftOption(id, title, func(live *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		if decision {
			blocked := unavailableDecision(live, id, row.value.off)
			s, resolve, err := decisionSheet(live.ID+"/"+id, row.value.decider, blocked)
			if err != nil {
				return nil, nil, err
			}
			return s, func() error {
				chosen, err := resolve()
				if err == nil {
					row.value.decider = chosen
				}
				return err
			}, nil
		}
		// Use the draft's offered levels, including an unsaved override
		// or a newly fetched catalog. Known reads the published override.
		levels := row.capabilities.listed
		if row.value.levels != "" {
			levels = strings.Split(row.value.levels, ",")
		} else if len(levels) == 0 && row.saved.levels == "" && live.ID != "" && e.draft.fetched == nil {
			levels = live.Known(id)
		}
		known := len(levels) != 0
		if !known {
			levels = row.supportedLevels()
		}
		var before []string
		if row.value.efforts != "" {
			before = strings.Split(row.value.efforts, ",")
		}
		s, resolve := reasoningSheet(id, levels, known, before, row.value.off, row.value.decider)
		return s, func() error {
			if !s.Dirty() {
				return nil
			}
			off, selected, err := resolve()
			if err == nil {
				row.value.off, row.value.efforts = off, strings.Join(selected, ",")
			}
			return err
		}, nil
	})
}

func (d *Manager) modelEffortBy(p ProviderInfo, m widgets.Item) {
	const title = "按轮选择推理强度"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		before := cfg.ModelEffortDeciders[ref]
		blocked := effortUnavailable(live, m.ID, cfg)

		s, resolve, err := decisionSheet(ref, before, blocked)
		if err != nil {
			return nil, err
		}
		s.Apply = func(ctx context.Context) (string, error) {
			current, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			now, err := settings.RefChecked()
			if err != nil {
				return "", err
			}
			if now.ModelEffortDeciders[ref] != before || effortUnavailable(current, m.ID, now) != blocked {
				return "", core.ErrChanged
			}

			chosen, err := resolve()
			if err != nil {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", provider.SetModelEffortBy(ref, chosen)
		}
		return s, ctx.Err()
	})
}
