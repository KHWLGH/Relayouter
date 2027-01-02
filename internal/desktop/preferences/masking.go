package preferences

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/projectmask"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (v *Configuration) maskEnabled() bool {
	if v != nil {
		for _, f := range v.Fields {
			if f.Key == "maskingOff" {
				return f.Inline == true
			}
		}
	}
	return false
}

// Magpie keeps individual choices while the master switch is off. Enabling
// an empty policy starts with the same secret detection as Magpie.
func setMasking(was, next bool) error {
	return settings.Edit(func(s *settings.Settings) error {
		if masking.WantedIn(s) != was {
			return core.ErrChanged
		}
		s.MaskingOff = !next
		if next && !masking.WantedIn(s) {
			s.Redact = true
		}
		return nil
	})
}

func (d *Editor) MaskingSwitch(c *ui.Context) {
	if d.Settings.Data == nil {
		if d.Settings.Issue != "" {
			widgets.Tip(c, widgets.Label(c, "设置读取失败", 13, widgets.Body), d.Settings.Issue)
		}
		return
	}
	current := d.Settings.Data.maskEnabled()
	busy := d.Saving || d.Settings.Busy || d.Settings.Issue != ""
	toggle := func() {
		d.Host.ChangeAfter("请求脱敏"+widgets.EnabledText(!current), func() error {
			return setMasking(current, !current)
		}, func() {
			if !current && settings.Ref().RedactPersonal {
				d.Host.SetAccountVisibility(false)
			}
		})
	}
	widgets.TextAction(c, "启用脱敏", toggle).Height(30).Disabled(busy).Children(func() {
		widgets.Label(c, "启用脱敏", 13, widgets.Ink)
	})
	on := current
	sw := widgets.Switch(c.Key("开关 启用脱敏"), &on).Label(i18n.T("开关 启用脱敏")).Disabled(busy)
	widgets.Tip(c, sw, "网关默认策略，Agent、网关密钥和路由可单独指定").OnChange(toggle)
}

func (d *Editor) MaskSettings(c *ui.Context, v *Configuration) {
	widgets.ScrollPage(c, d.Sub, func() {
		if d.Sub == "测试脱敏" {
			d.maskTester(c, v)
			return
		}
		fields := make(map[string]Preference)
		for _, f := range v.Fields {
			if f.Category == "脱敏" {
				fields[f.Key] = f
			}
		}
		row := func(key string) {
			if f, ok := fields[key]; ok {
				d.settingRow(c.Key(key), f, d.ContentWidth)
			}
		}
		recognition := func() {
			widgets.SectionLabel(c, "识别范围")
			row("redact")
			widgets.LinkRow(c, "自定义规则", fmt.Sprintf("%d 条，和密钥一起识别", v.ruleCount), d.EditRules)
			row("redactPersonal")
			widgets.LinkRow(c, "个人信息类别", fields["redactKinds"].Value, d.editMaskCategories)
			d.maskReaderLink(c, false)
			row("redactModelStrict")
			widgets.LinkRow(c, "自定义敏感词", fields["redactWords"].Value, func() { d.maskWords(false) })
			row("redactWordsWhole")
			row("redactWordsAnyCase")
		}
		handling := func() {
			widgets.SectionLabel(c, "处理方式")
			widgets.LinkRow(c, "按类型处理", fmt.Sprintf("%d 项自定义", v.actionCount), d.editMaskActions)
			widgets.LinkRow(c, "例外名单", fmt.Sprintf("%d 项，按原文发送", v.allowCount), func() { d.maskWords(true) })
			widgets.LinkRow(c, "项目脱敏例外", i18n.F("%d 个目录", v.unmaskedCount), d.maskProjects)
			row("redactShape")
			row("redactImagesOff")
			if fields["redactImagesOff"].Inline == true {
				d.maskReaderLink(c, true)
				row("redactImagesStrict")
			}
			row("redactNewGroups")
			row("maskAlert")
		}
		if d.ContentWidth >= 820 {
			ui.Row(c).FillWidth().Gap(28).AlignItems(ui.Start).Children(func() {
				widgets.Flex(ui.Column(c)).Children(recognition)
				widgets.Flex(ui.Column(c)).Children(handling)
			})
		} else {
			recognition()
			handling()
		}
		widgets.SectionLabel(c, "路由与原文发送")
		d.maskRouteRow(c)
	})
}

func (d *Editor) maskWords(allow bool) {
	title, hint := "自定义敏感词", "每行一个词。匹配的文本将按敏感词的处理方式操作。"
	if allow {
		title, hint = "例外名单", "每行一个完整值，忽略大小写。个人信息可用 * 通配，密钥和自定义规则需完整匹配。自定义敏感词优先。"
	}
	d.maskList(title, hint, func(s *settings.Settings) *[]string {
		if allow {
			return &s.RedactAllow
		}
		return &s.RedactWords
	}, nil)
}

func (d *Editor) maskProjects() {
	d.maskList("项目脱敏例外", "每行填写一个本机项目目录的绝对路径。来自这些目录及子目录的本机 Agent 请求可能按原文发送，包括密钥和个人信息。强制脱敏规则仍然有效。",
		func(s *settings.Settings) *[]string { return &s.UnmaskedProjects }, projectmask.Check)
}

func (d *Editor) maskList(title, hint string, values func(*settings.Settings) *[]string, check func(string) (string, error)) {
	d.Host.Prepare(title, func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		old := *values(&s)
		text := strings.Join(old, "\n")
		reveal := len(old) == 0
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.Paragraph(c, hint)
			widgets.Row(c, 36).Children(func() {
				label := "显示并编辑"
				if reveal {
					label = "隐藏内容"
				}
				widgets.Flex(widgets.Label(c, fmt.Sprintf("已保存 %d 项", len(old)), 14, widgets.Body))
				widgets.Button(c, label, false, func() { reveal = !reveal })
			})
			if !reveal {
				return
			}
			widgets.Area(c, "每行一项", &text, 240)
		}, Dismiss: func() { text, old = "", nil }, Apply: func(context.Context) (string, error) {
			var next []string
			for line := range strings.SplitSeq(text, "\n") {
				if word := strings.TrimSpace(line); word != "" {
					// Validate new folders outside the settings lock. An old
					// folder may no longer exist but can still be removed.
					if check != nil && !slices.Contains(old, word) {
						checked, err := check(word)
						if err != nil {
							return "", errors.New("请填写已有本机项目目录的绝对路径，不能使用整个驱动器、用户主目录或其上级目录。")
						}
						word = checked
					}
					next = append(next, word)
				}
			}
			return "", settings.Edit(func(s *settings.Settings) error {
				target := values(s)
				if !slices.Equal(*target, old) {
					return core.ErrChanged
				}
				*target = next
				return nil
			})
		}}, nil
	})
}

type maskPreview struct {
	text                      string
	replaced, warned, blocked int
}

func (r *maskPreview) count(action string) {
	switch action {
	case redact.Block:
		r.blocked++
	case redact.Warn:
		r.warned++
	default:
		r.replaced++
	}
}

func previewMask(sample string, s settings.Settings) *maskPreview {
	var result maskPreview
	if !s.Redact && !s.RedactPersonal && len(s.RedactWords) == 0 {
		s.Redact, s.RedactPersonal = true, true
	}
	options := redact.Options{
		Secrets: s.Redact, Personal: s.RedactPersonal, Words: s.RedactWords,
		WordsWhole: s.RedactWordsWhole, WordsAnyCase: s.RedactWordsAnyCase, Rules: s.RedactRules,
		Kinds: s.RedactKinds, Shape: s.RedactShape, Actions: s.RedactActions, Allow: s.RedactAllow,
		Seen: func(h redact.Hit) { result.count(h.Action) },
	}
	result.text = redact.Preview(sample, options)
	return &result
}

// The full preview is opt-in. Magpie can start a local model download or
// invoke an installed plugin's rule pack when this path runs.
func previewGatewayMask(sample string) (*maskPreview, error) {
	return gwmw.Safely(func() *maskPreview {
		text, hits, _ := masking.Preview(sample)
		result := &maskPreview{text: text}
		for _, h := range hits {
			result.count(h.Action)
		}
		return result
	})
}

type maskTest struct {
	sample string
	full   bool
	source *Configuration
	result core.Dataset[maskPreview]
}

func (d *Editor) maskTester(c *ui.Context, v *Configuration) {
	panel := ui.Column(c.Key("脱敏测试")).FillWidth().Shrink(0)
	test := ui.Local(panel, "test", func() maskTest { return maskTest{} })
	discard := func() { core.DiscardData(&test.result) }
	clear := func() {
		discard()
		test.sample = ""
	}
	panel.OnUnmount(clear)
	if test.source != v {
		discard()
		test.source = v
	}
	run := func() {
		sample, full := test.sample, test.full
		core.LoadData(d.Runtime, &test.result, true, func(ctx context.Context) (*maskPreview, error) {
			s, err := settings.LoadChecked()
			if err != nil {
				return nil, err
			}
			if full {
				result, err := previewGatewayMask(sample)
				if err != nil {
					return nil, fmt.Errorf("检测失败，请检查本机模型和插件规则包")
				}
				return result, ctx.Err()
			}
			return previewMask(sample, s), ctx.Err()
		})
	}
	panel.Children(func() {
		widgets.Row(c, 44).Gap(6).Children(func() {
			selectMode := func(full bool) {
				if test.full != full {
					discard()
					test.full = full
				}
			}
			widgets.Segment(c, "文本规则", "文本规则", !test.full, func() { selectMode(false) })
			widgets.Segment(c, "完整检测", "完整检测", test.full, func() { selectMode(true) })
			note := "仅使用本机文本规则"
			if !v.maskEnabled() {
				note = "网关默认关闭，按已保存的规则预览"
			}
			if test.full {
				note = "使用网关配置，可能下载模型并调用插件规则包"
				if !v.maskEnabled() {
					note = "按默认密钥和个人信息规则检测，可调用插件规则包"
				}
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, note, 13, widgets.Body)).MarginLeft(6), note)
		})
		height := min(float32(175), max(82, (d.ContentHeight-264)/2))
		ui.TextArea(c.Key("待检查文本"), &test.sample).Label(i18n.T("待检查文本")).Placeholder(i18n.T("输入待检查文本")).
			FillWidth().Height(height).Padding(12).Border(1, widgets.Line).Background(widgets.Soft).Radius(6).FontSize(14).OnChange(discard)
		widgets.Row(c, 48).Gap(8).Children(func() {
			if v := test.result.Data; v != nil {
				summary := fmt.Sprintf("替换 %d 处   仅提醒 %d 处   拦截 %d 处", v.replaced, v.warned, v.blocked)
				widgets.Flex(widgets.Label(c, summary, 13, widgets.Ink))
			} else {
				ui.Spacer(c)
			}
			widgets.Button(c, "清空", false, clear).Disabled(test.sample == "")
			widgets.Button(c, "预览结果", true, run).Disabled(test.sample == "" || test.result.Busy || d.Settings.Busy || d.Saving)
		})
		core.ShowData(run, c, &test.result, func(c *ui.Context, result *maskPreview) {
			widgets.Rule(c)
			ui.Column(c).PaddingY(12).FillWidth().Shrink(0).Children(func() { widgets.Paragraph(c, result.text) })
		})
	})
}
