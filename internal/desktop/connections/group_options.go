package connections

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type waitOption struct{ mode, seconds string }

func waitFor(n int) waitOption {
	switch {
	case n < 0:
		return waitOption{mode: "off"}
	case n > 0:
		return waitOption{mode: "custom", seconds: strconv.Itoa(n)}
	}
	return waitOption{}
}

func (w waitOption) value(off int) int {
	if w.mode == "off" {
		return off
	}
	if w.mode == "custom" {
		n, err := strconv.Atoi(strings.TrimSpace(w.seconds))
		if err != nil || n <= 0 {
			return 0
		}
		return n
	}
	return 0
}

func (w *waitOption) row(c *ui.Context, title, off, hint string) {
	widgets.Row(c, 42).Children(func() {
		widgets.Label(c, title, 14, widgets.Ink)
		ui.Spacer(c)
		widgets.ChoiceBar(c, title, w.mode, []widgets.NamedValue{{Name: "跟随全局"}, {Value: "off", Name: off}, {Value: "custom", Name: "自定义"}}, false, func(id string) { w.mode = id })
	})
	if w.mode == "custom" {
		widgets.Row(c, 40).Gap(8).Children(func() {
			widgets.Flex(providerInput(c, title+"秒数", hint, &w.seconds))
			widgets.Label(c, "秒", 14, widgets.Body)
		})
	}
}

type groupOptions struct {
	first, patience    waitOption
	match, exclude     string
	confidence, prompt string
}

func groupOptionsFor(g provider.Group) groupOptions {
	v := groupOptions{first: waitFor(g.FirstToken), patience: waitFor(g.Patience), match: strings.Join(g.Match, "\n"), exclude: strings.Join(g.Exclude, "\n"), prompt: g.ClassifyPrompt}
	if g.IntentSure != nil {
		v.confidence = strconv.FormatFloat(*g.IntentSure, 'f', -1, 64)
	}
	return v
}

func (v groupOptions) validate() string {
	if s := strings.TrimSpace(v.confidence); s != "" {
		if n, err := strconv.ParseFloat(s, 64); err != nil || !(n >= 0 && n <= 1) {
			return "意图置信度应为 0 至 1 之间的数字，留空使用默认值"
		}
	}
	if utf8.RuneCountInString(strings.TrimSpace(v.prompt)) > provider.MaxClassifyPrompt {
		return i18n.F("意图分类说明最多可填写 %d 个字符", provider.MaxClassifyPrompt)
	}
	return v.waitProblem()
}

func (v groupOptions) waitProblem() string {
	if v.first.mode == "custom" && v.first.value(provider.FirstTokenWait) == 0 {
		return "请为首个词元超时填写正整数秒数"
	}
	if n := v.patience.value(provider.PatienceOff); v.patience.mode == "custom" && (n < 1 || n > provider.PatienceLongest) {
		return i18n.F("成员繁忙等待时间应为 1 至 %d 秒", provider.PatienceLongest)
	}
	return ""
}

func (v groupOptions) apply(g *provider.Group) {
	g.FirstToken, g.Patience = v.first.value(provider.FirstTokenWait), v.patience.value(provider.PatienceOff)
	g.Match, g.Exclude = ruleFolders(v.match), ruleFolders(v.exclude)
	g.ClassifyPrompt, g.IntentSure = strings.TrimSpace(v.prompt), nil
	if s := strings.TrimSpace(v.confidence); s != "" {
		n, _ := strconv.ParseFloat(s, 64)
		g.IntentSure = &n
	}
}

func (e *groupEditor) advanced(c *ui.Context) {
	g, v := &e.group, &e.options
	detail := "超时、排队与模型匹配"
	if v.waitProblem() != "" {
		detail = "请检查等待时间"
	}
	if e.advancedOpen {
		detail = "收起"
	}
	widgets.SheetLink(c, "高级设置", detail, func() { e.advancedOpen = !e.advancedOpen })
	if !e.advancedOpen {
		return
	}
	widgets.FormSection(c, "等待与切换", "本组设置优先于全局设置。流式请求迟迟没有内容时，网关会尝试下一位成员。")
	v.first.row(c, "首个词元超时", "不限时", "例如 30")
	v.patience.row(c, "成员繁忙等待", "不等待", i18n.F("1 至 %d", provider.PatienceLongest))
	if g.Routing != provider.Manual {
		widgets.SheetSwitch(c, "达到并发或频率上限时优先排队", g.WaitFull, false, func(on bool) { g.WaitFull = on })
		if g.Routing != provider.Rotate {
			current := ""
			if g.Sink {
				current = "sink"
			} else if g.NoSink {
				current = "keep"
			}
			widgets.Row(c, 44).Children(func() {
				widgets.Label(c, "触发限流后", 14, widgets.Ink)
				ui.Spacer(c)
				widgets.ChoiceBar(c, "触发限流后", current, []widgets.NamedValue{{Name: "跟随全局"}, {Value: "sink", Name: "移至末尾"}, {Value: "keep", Name: "保留位置"}}, false, func(id string) { g.Sink, g.NoSink = id == "sink", id == "keep" })
			})
		}
	}
	widgets.FormSection(c, "自动纳入模型", "每行填写一个模式，例如 openrouter/*:free，正则表达式以 re: 开头。排除列表也适用于嵌套路由组中的模型。")
	widgets.Area(c, "匹配模式", &v.match, 68)
	widgets.Area(c, "排除模型或模式", &v.exclude, 68)
}
