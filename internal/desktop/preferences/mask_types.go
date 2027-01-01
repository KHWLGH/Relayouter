package preferences

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func categoryCount(choices map[string]bool) string {
	n := 0
	for _, category := range redact.Categories {
		on, ok := choices[category.ID]
		if !ok {
			on = category.On
		}
		if on {
			n++
		}
	}
	return fmt.Sprintf("内置已选 %d / %d 项", n, len(redact.Categories))
}

func (d *Editor) editMaskCategories() {
	d.Host.Prepare("个人信息类别", func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		original := s.RedactKinds
		packs := pii.RulePacks()
		choices := map[string]bool{}
		maps.Copy(choices, original)
		reset := func() {
			for _, category := range redact.Categories {
				delete(choices, category.ID)
			}
		}
		return &core.Sheet{Title: "个人信息类别", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "个人信息脱敏会识别邮箱、电话、证件号和银行卡号。还可以选择以下类别。")
			widgets.Row(c, 38).Children(func() {
				widgets.Flex(widgets.Label(c, categoryCount(choices), 14, widgets.Body))
				widgets.Button(c, "重置内置类别", false, reset)
			})
			categorySwitch := func(id, label string, defaultOn bool) {
				on, ok := choices[id]
				if !ok {
					on = defaultOn
				}
				widgets.SheetSwitch(c.Key(id), label, on, false, func(selected bool) {
					choices[id] = selected
				})
				widgets.Rule(c)
			}
			for _, category := range redact.Categories {
				categorySwitch(category.ID, widgets.MaskKindName(category.ID), category.On)
			}
			for _, pack := range packs {
				if pack.Off {
					continue
				}
				widgets.SectionLabel(c, "规则包 "+widgets.Fallback(pack.Name.Pick(i18n.Lang()), pack.ID))
				if pack.Err() != nil {
					widgets.Paragraph(c, "规则包不可用，个人信息脱敏可能拦截请求。请在插件中检查。")
					continue
				}
				for _, category := range pack.Categories {
					categorySwitch(category.ID, widgets.Fallback(category.Name.Pick(i18n.Lang()), category.Label), category.On)
				}
			}
		}, Apply: func(context.Context) (string, error) {
			return "", settings.Edit(func(latest *settings.Settings) error {
				if !maps.Equal(latest.RedactKinds, original) {
					return core.ErrChanged
				}
				latest.RedactKinds = maps.Clone(choices)
				return nil
			})
		}}, nil
	})
}

var maskActionOptions = []widgets.NamedValue{
	{Name: "替换"}, {Value: redact.Warn, Name: "仅提醒"}, {Value: redact.Block, Name: "拦截"},
}

func maskActionKinds(s settings.Settings) []string {
	kinds := []string{"API_KEY", "PRIVATE_KEY", "TOKEN", "PASSWORD", "SECRET", "TERM"}
	add := func(k string) {
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	for _, r := range s.RedactRules {
		add(redact.RuleKind(r.Kind))
	}
	for _, k := range []string{"EMAIL", "PHONE", "ID_CARD", "BANK_CARD", "PERSON", "ADDRESS", "ACCOUNT"} {
		add(k)
	}
	for _, category := range redact.Categories {
		for _, k := range category.Kinds {
			add(k)
		}
	}
	for _, pack := range pii.RulePacks() {
		if !pack.Off {
			for _, category := range pack.Categories {
				add(category.Label)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.RedactActions)) {
		add(k)
	}
	return kinds
}

func (d *Editor) editMaskActions() {
	d.Host.Prepare("按类型处理", func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		kinds := maskActionKinds(s)
		before := s.RedactActions
		actions := map[string]string{}
		maps.Copy(actions, before)
		var query string
		return &core.Sheet{Title: "按类型处理", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "「替换」会隐藏命中的内容，「仅提醒」会记录并按原文发送，「拦截」会阻止整条请求。")
			widgets.SearchField(c, "查找类型", &query, "查找类型或标识").Label(i18n.T("查找类型"))
			count := 0
			for _, kind := range kinds {
				title := widgets.MaskKindName(kind)
				if !widgets.Matches(query, title, kind) {
					continue
				}
				count++
				widgets.Row(c.Key(kind), 44).Gap(6).Children(func() {
					widgets.Tip(c, widgets.Flex(widgets.Label(c, title, 14, widgets.Ink)), kind)
					widgets.SheetChoices(c, kind, actions[kind], maskActionOptions, func(value string) {
						if value == "" {
							delete(actions, kind)
						} else {
							actions[kind] = value
						}
					})
				})
				widgets.Rule(c)
			}
			if count == 0 {
				widgets.Empty(c, "暂无匹配的类型")
			}
		}, Apply: func(context.Context) (string, error) {
			return "", settings.Edit(func(latest *settings.Settings) error {
				if !maps.Equal(latest.RedactActions, before) {
					return core.ErrChanged
				}
				latest.RedactActions = maps.Clone(actions)
				return nil
			})
		}}, nil
	})
}
