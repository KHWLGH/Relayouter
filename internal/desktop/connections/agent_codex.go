package connections

import (
	"slices"
	"strconv"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/modelchoices"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func codexSettings() []agentSetting {
	tiers := []widgets.NamedValue{
		{Value: "", Name: "跟随请求"}, {Value: settings.CodexTierStandard, Name: "标准"},
		{Value: "priority", Name: "快速"}, {Value: "ultrafast", Name: "极速"},
	}
	rows := []agentSetting{
		agentPreference("Codex 服务等级", tiers, provider.CodexServiceTier, provider.SetCodexServiceTier),
		agentPreference("多 Agent V1", agentOnOff,
			func() string { return strconv.FormatBool(settings.Ref().CodexAgentsV1) },
			func(v string) error { return provider.SetCodexAgentsV1(v == "true") }),
	}
	// Background work may use a model hidden from the new-session menu.
	// Respect provider restrictions and the global exclusions on every save.
	entries := provider.CodexBackgroundModels()
	models := make([]widgets.NamedValue, 0, len(entries))
	for _, entry := range entries {
		models = append(models, widgets.NamedValue{Value: entry.ID, Name: entry.ID})
	}
	add := func(name string, resets []widgets.NamedValue, read func() string, write func(string) error) {
		choices := append(slices.Clone(resets), models...)
		row := agentPreference(name, choices, read, func(v string) error {
			if !slices.ContainsFunc(resets, func(item widgets.NamedValue) bool { return item.Value == v }) &&
				!slices.ContainsFunc(provider.CodexBackgroundModels(), func(entry provider.Entry) bool { return entry.ID == v }) {
				return core.ErrChanged
			}
			return write(v)
		})
		for _, entry := range entries {
			if entry.ID == row.value {
				row.model = &agent.Option{Ref: entry.ID}
				if entry.Group != "" {
					row.model.Group = agent.RoutingGroups
				} else {
					row.model.Icon = entry.Provider.Icon
				}
				break
			}
		}
		rows = append(rows, row)
	}
	defaults := []widgets.NamedValue{{Value: "", Name: "Codex 默认"}}
	add("自动审核模型", append(defaults, widgets.NamedValue{Value: settings.CodexAutoReviewSession, Name: "跟随会话"}),
		func() string { return settings.Ref().CodexAutoReview }, provider.SetCodexAutoReview)
	add("主页建议模型", defaults, provider.CodexSuggestionsModel, provider.SetCodexSuggestionsModel)
	add("轻量替代模型", defaults, provider.CodexSmallModel, provider.SetCodexSmallModel)
	rows = append(rows, codexImageSetting())

	modes := append(defaults, widgets.NamedValue{Value: "off", Name: "停用"})
	for _, job := range []struct {
		name  string
		field func(*settings.Settings) *string
	}{
		{"会话标题模型", func(s *settings.Settings) *string { return &s.CodexTitles }},
		{"会话描述模型", func(s *settings.Settings) *string { return &s.CodexDescriptions }},
		{"输入预测模型", func(s *settings.Settings) *string { return &s.CodexPredictions }},
	} {
		current := *job.field(settings.Ref())
		add(job.name, modes, func() string { return *job.field(settings.Ref()) }, func(v string) error {
			return settings.Edit(func(s *settings.Settings) error {
				field := job.field(s)
				if *field != current {
					return core.ErrChanged
				}
				*field = v
				return nil
			})
		})
	}
	return rows
}

func codexImageSetting() agentSetting {
	options := func() []widgets.NamedValue {
		defer provider.Hold()()
		return append([]widgets.NamedValue{{Name: "ChatGPT 账号（默认）"}, {Value: settings.CodexImagesSession, Name: "跟随会话供应商"}}, modelchoices.ImageModelOptions(*settings.Ref())...)
	}
	has := func(items []widgets.NamedValue, v string) bool {
		return slices.ContainsFunc(items, func(item widgets.NamedValue) bool { return item.Value == v })
	}
	row := agentPreference("图像生成模型", options(), func() string { return settings.Ref().CodexImages }, func(v string) error {
		if !has(options(), v) {
			return core.ErrChanged
		}
		return provider.SetCodexImages(v)
	})
	row.hint = "仅影响 Codex 自带的绘图工具。跟随会话时，Magpie 会从当前供应商选择绘图模型。"
	if !has(row.options, row.value) {
		row.hint = "当前图像模型不可用，请重新选择。原设置为 " + row.value
	}
	return row
}
