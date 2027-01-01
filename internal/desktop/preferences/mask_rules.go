package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type ruleDraft struct {
	kind, method, pattern string
}

type ruleEditor struct {
	rows     []ruleDraft
	selected int
	raw      bool
	text     string
}

func (e *ruleEditor) populate(rules []redact.Rule) {
	e.rows = nil
	e.selected = 0
	for _, rule := range rules {
		item := ruleDraft{kind: rule.Kind, method: "前缀", pattern: rule.Prefix}
		if rule.Regex != "" {
			item.method, item.pattern = "正则表达式", rule.Regex
		}
		e.rows = append(e.rows, item)
	}
}

func (e *ruleEditor) rules() ([]redact.Rule, error) {
	var rules []redact.Rule
	if e.raw {
		data := strings.TrimSpace(e.text)
		dec := json.NewDecoder(strings.NewReader(data))
		dec.DisallowUnknownFields()
		if !strings.HasPrefix(data, "[") || !json.Valid([]byte(data)) || dec.Decode(&rules) != nil {
			return nil, errors.New("请检查 JSON 数组与字段")
		}
	} else {
		for _, item := range e.rows {
			rule := redact.Rule{Kind: item.kind}
			if item.method == "正则表达式" {
				rule.Regex = item.pattern
			} else {
				rule.Prefix = item.pattern
			}
			rules = append(rules, rule)
		}
	}
	if len(rules) > redact.MaxRules {
		return nil, fmt.Errorf("最多可保存 %d 条规则", redact.MaxRules)
	}
	// Check each entry separately. CheckRules includes the user's raw
	// pattern in its errors, which should stay out of notices and logs.
	var checked []redact.Rule
	for i, r := range rules {
		item, err := redact.CheckRules([]redact.Rule{r})
		if err != nil {
			switch {
			case strings.TrimSpace(r.Prefix) == "":
				return nil, fmt.Errorf("第 %d 条正则表达式须符合 RE2 语法，最多 300 字节，且不能匹配空文本", i+1)
			case strings.TrimSpace(r.Regex) != "":
				return nil, fmt.Errorf("第 %d 条规则只能选前缀或正则表达式中的一种", i+1)
			default:
				return nil, fmt.Errorf("第 %d 条规则的前缀长度须为 3 至 64 字节", i+1)
			}
		}
		if len(item) == 0 {
			return nil, fmt.Errorf("请填写第 %d 条规则的匹配内容，或移除该规则", i+1)
		}
		if prev := slices.Index(checked, item[0]); prev >= 0 {
			return nil, fmt.Errorf("第 %d 条规则和第 %d 条重复", i+1, prev+1)
		}
		checked = append(checked, item[0])
	}
	return checked, nil
}

func (e *ruleEditor) switchMode() error {
	rules, err := e.rules()
	if err != nil {
		return err
	}
	if e.raw {
		e.populate(rules)
		e.text = ""
	} else {
		if rules == nil {
			rules = []redact.Rule{}
		}
		data, err := json.MarshalIndent(rules, "", "  ")
		if err != nil {
			return err
		}
		e.text = string(data)
	}
	e.raw = !e.raw
	return nil
}

func (e *ruleEditor) view(c *ui.Context, sheet *core.Sheet) {
	widgets.Row(c, 36).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, "密钥脱敏开启时生效", 13, widgets.Body))
		mode := "JSON 编辑"
		if e.raw {
			mode = "表单编辑"
		}
		widgets.Button(c, mode, false, func() {
			sheet.Issue = ""
			if err := e.switchMode(); err != nil {
				sheet.Issue = core.ErrorText(err)
			}
		})
		if !e.raw {
			widgets.IconButton(c, "plus", "添加规则", true, func() {
				e.selected = len(e.rows)
				e.rows = append(e.rows, ruleDraft{method: "前缀"})
				sheet.Issue = ""
			}).Disabled(len(e.rows) >= redact.MaxRules)
		}
	})
	if e.raw {
		widgets.Area(c, "规则   /   JSON 数组", &e.text, 305)
		return
	}
	if len(e.rows) == 0 {
		widgets.Empty(c, "暂无自定义规则")
		return
	}
	row := &e.rows[e.selected]
	form := c.Key(e.selected)
	widgets.Input(form, "类型标识", "如 PROJECT_KEY，留空使用 CUSTOM", &row.kind)
	widgets.Choice(form, "匹配方式", &row.method, []string{"前缀", "正则表达式"})
	hint := "前缀长度为 3 至 64 字节，后接至少 8 个字母、数字、下划线或连字符"
	if row.method == "正则表达式" {
		hint = "使用 RE2 语法。有捕获组时取第一个捕获组。"
	}
	widgets.Input(form, "匹配内容", "", &row.pattern)
	ui.Text(c, i18n.T(hint)).FillWidth().FontSize(13).TextColor(widgets.Body).MarginY(8)
	widgets.SectionLabel(c, fmt.Sprintf("全部规则（%d）", len(e.rows)))
	for i, rule := range e.rows {
		label := fmt.Sprintf("规则 %d", i+1)
		widgets.Row(c.Key(label), 42).Gap(8).Children(func() {
			b := widgets.Flex(widgets.Action(c, "编辑"+label, func() { e.selected = i })).Height(34).Gap(12).PaddingX(8)
			if e.selected == i {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				widgets.Label(c, fmt.Sprint(i+1), 13, widgets.Body).Width(19)
				widgets.Flex(widgets.Label(c, redact.RuleKind(rule.kind), 14, widgets.Ink))
				widgets.Label(c, rule.method, 13, widgets.Body)
				widgets.Icon(c, "edit", 15, widgets.Body)
			})
			widgets.Quick(c, "trash", "移除"+label, func() {
				e.rows = slices.Delete(e.rows, i, i+1)
				if i < e.selected {
					e.selected--
				}
				e.selected = max(0, min(e.selected, len(e.rows)-1))
				sheet.Issue = ""
			})
		})
	}
}

func (d *Editor) EditRules() {
	d.Host.Prepare("自定义规则", func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		initial := s.RedactRules
		editor := ruleEditor{}
		editor.populate(initial)
		sheet := &core.Sheet{Title: "自定义脱敏规则"}
		sheet.Dirty = func() bool {
			rules, err := editor.rules()
			return err != nil || !slices.Equal(initial, rules)
		}
		sheet.Body = func(c *ui.Context) { editor.view(c, sheet) }
		sheet.Dismiss = func() { editor = ruleEditor{} }
		sheet.Apply = func(context.Context) (string, error) {
			rules, err := editor.rules()
			if err != nil {
				return "", err
			}
			return "", settings.Edit(func(latest *settings.Settings) error {
				if !slices.Equal(latest.RedactRules, initial) {
					return core.ErrChanged
				}
				latest.RedactRules = rules
				return nil
			})
		}
		return sheet, nil
	})
}
