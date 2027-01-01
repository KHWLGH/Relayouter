package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/modelchoices"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Keep presentation separate from the stored definition and from the
// installation preview. Magpie caches translations by original text.
type translations struct {
	lang     string
	byText   map[string]string
	original bool
}

func (t translations) available() bool {
	return len(t.byText) > 0 && t.lang == i18n.Lang()
}

func (t translations) show(text string) string {
	if !t.original && t.available() {
		if translated := t.byText[text]; translated != "" {
			return translated
		}
	}
	return text
}

func (t *translations) toggleLabel() string {
	if t.original {
		return "显示译文"
	}
	return "显示原文"
}

func (item marketEntry) about() string {
	if item.skill != nil {
		return item.skill.Description
	}
	if item.server != nil {
		return item.server.Description
	}
	return ""
}

func (page *marketResults) abouts(details marketDetails) []library.TranslateItem {
	var items []library.TranslateItem
	for _, entry := range page.entries {
		text := entry.about()
		if text == "" && entry.skill != nil {
			if d := details["about:"+entry.skill.ID]; d != nil && d.Data != nil {
				text = d.Data.description
			}
		}
		if text != "" && entry.custom == nil {
			items = append(items, library.TranslateItem{Name: entry.title, Text: text})
		}
	}
	return items
}

func skillAbouts(rows []Resource) []library.TranslateItem {
	var items []library.TranslateItem
	for _, r := range rows {
		if r.Note != "" {
			items = append(items, library.TranslateItem{Text: r.Note})
		}
	}
	return items
}

type translationTarget struct {
	model, source   string
	reason, setting string
}

func translationDestination(installed bool) (translationTarget, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return translationTarget{}, err
	}
	defer provider.Hold()()
	dst := translationTarget{setting: "翻译模型"}
	switch {
	case s.Translate == "off":
		dst.reason = "翻译已关闭，简介按原文显示。"
		return dst, nil
	case !installed && s.Translate == "" && !s.TranslateOK:
		dst.reason = "尚未允许翻译市场简介。请指定翻译模型或允许自动翻译。"
		dst.setting = "允许自动翻译市场简介"
		return dst, nil
	}
	ref := s.Translate
	if _, _, ok := provider.Resolve(ref); ref == "" || !ok {
		ref, err = modelchoices.AutoTextModel(s)
		if err != nil {
			return dst, err
		}
		dst.source = "自动选择"
		if s.Translate != "" {
			dst.source = "原模型不可用，本次自动选择"
		}
	}
	p, model, ok := provider.Resolve(ref)
	if !ok || ref == "" {
		dst.reason = "没有可用的翻译模型。"
		return dst, nil
	}
	dst.model = ref
	if installed {
		// Require a grant for the actual provider of an installed skill.
		// The native handler rechecks consent before each model request,
		// removes names and constrains routing to that provider.
		dst.model = p.ID + "/" + model
		if s.TranslateSkills[p.ID] != settings.SkillsTranslated {
			dst.setting = "技能简介翻译授权"
			dst.reason = "尚未允许将已安装技能的简介发送给「" + p.Shown() + "」。可在设置中单独管理该供应商的授权。"
		}
	}
	return dst, nil
}

type translationPlan struct {
	lang      string
	target    translationTarget
	installed bool
	items     []library.TranslateItem
	cached    map[string]string
	more      bool
}

func prepareTranslation(installed bool, items []library.TranslateItem) (translationPlan, error) {
	target, err := translationDestination(installed)
	p := translationPlan{lang: i18n.Lang(), installed: installed, target: target, cached: map[string]string{}}
	if err != nil || target.reason != "" {
		return p, err
	}
	seen := map[string]bool{}
	cached := library.TranslatedAbouts(p.lang, items)
	for i, item := range items {
		if seen[item.Text] || !library.NeedsTranslation(p.lang, item.Text) {
			continue
		}
		seen[item.Text] = true
		if cached[i] != "" {
			p.cached[item.Text] = cached[i]
			continue
		}
		// Same per-call bound as Magpie's TranslateAboutsBy.
		if len(p.items) == 40 {
			p.more = true
			continue
		}
		if installed {
			item.Name = ""
		}
		p.items = append(p.items, item)
	}
	return p, nil
}

func (p translationPlan) run(ctx context.Context, client magpieapi.Client, gw *gateway.Server) (map[string]string, error) {
	now, err := translationDestination(p.installed)
	if err != nil {
		return nil, err
	}
	if now != p.target || now.reason != "" || p.lang != i18n.Lang() {
		return nil, core.ErrChanged
	}
	out := maps.Clone(p.cached)
	if len(p.items) == 0 {
		return out, nil
	}
	var response struct {
		Texts           []string
		Off, Unanswered bool
	}
	if err := client.ModelJob(ctx, gw, "library/market/translate", map[string]any{"lang": p.lang, "installed": p.installed, "items": p.items}, &response); err != nil {
		return nil, err
	}
	if response.Off || response.Unanswered {
		return nil, core.ErrChanged
	}
	if len(response.Texts) != len(p.items) {
		return nil, errors.New("翻译结果不完整，已保留原文")
	}
	for i, text := range response.Texts {
		if strings.TrimSpace(text) != "" {
			out[p.items[i].Text] = text
		}
	}
	if len(out) == 0 {
		return nil, errors.New("未收到译文，已保留原文。请检查模型连接，稍后重试")
	}
	return out, nil
}

func (d *Library) translateDescriptions(view *translations, installed bool, items []library.TranslateItem) {
	var gw *gateway.Server
	if d.Running != nil {
		gw = d.Running.Server
	}
	const title = "翻译简介"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		p, err := prepareTranslation(installed, items)
		if err != nil {
			return nil, err
		}
		cached, n := len(p.cached), len(p.items)
		reason := p.target.reason
		if reason == "" && n == 0 && cached == 0 {
			reason = "当前列表没有需要翻译的简介。只处理已读取的简短简介。"
		}
		if reason == "" && n > 0 && gw == nil && cached == 0 {
			reason = "翻译需要本机正在运行的内置网关，请在「网关」中启动。"
		}
		if reason != "" {
			return &core.Sheet{Back: true, Title: title, Body: func(c *ui.Context) {
				widgets.Paragraph(c, reason)
				if p.target.model != "" {
					widgets.KeyValue(c, "目标模型", p.target.model)
				}
				if h, ok := d.Host.(interface{ FindSetting(string, string) }); ok && p.target.reason != "" {
					widgets.SheetLink(c, "前往设置", p.target.setting, func() { d.Host.PromptSheet(nil); h.FindSetting("模型与路由", p.target.setting) })
				}
			}}, ctx.Err()
		}
		verb := "翻译为中文"
		if gw == nil || n == 0 {
			p.items = nil
			verb = "显示已有译文"
		}
		var result map[string]string
		var stop atomic.Pointer[context.CancelFunc]
		return &core.Sheet{Title: title, Back: true, Resume: true, Transient: true, Submit: verb, Body: func(c *ui.Context) {
			if cached > 0 {
				widgets.KeyValue(c, "已有译文", fmt.Sprintf("%d 条，直接读取本机缓存", cached))
			}
			if len(p.items) == 0 {
				if n > 0 {
					widgets.Paragraph(c, "启动内置网关后可继续翻译其余简介。")
				}
				return
			}
			widgets.KeyValue(c, "目标模型", p.target.model)
			if p.target.source != "" {
				widgets.RawParagraph(c, p.target.source)
			}
			text := "市场条目的名称与简介"
			if installed {
				text = "已安装技能的简介正文，不包含技能名称和文件内容"
			}
			widgets.Paragraph(c, i18n.F("本次将发送 %d 条%s，可能产生模型费用。原文和配置会保留。", n, i18n.T(text)))
			if p.more {
				widgets.Paragraph(c, "本次最多翻译 40 条，完成后可再次点击翻译剩余简介。")
			}
			for _, item := range p.items {
				widgets.Rule(c)
				if item.Name != "" {
					widgets.SectionLabel(c, item.Name)
				}
				widgets.RawParagraph(c, item.Text)
			}
		}, Progress: func(c *ui.Context) {
			widgets.Paragraph(c, "正在翻译简介，已发送的请求可能仍会完成并产生费用。")
			if cancel := stop.Load(); cancel != nil {
				widgets.Button(c, "停止等待", false, *cancel)
			} else {
				c.After(100 * time.Millisecond)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop.Store(&cancel)
			defer stop.Store(nil)
			var err error
			result, err = p.run(ctx, magpieapi.Local, gw)
			if ctx.Err() != nil {
				return "", errors.New("已停止等待，保留原文。再次翻译会复用本机已有译文。")
			}
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已显示 %d / %d 条译文", len(result), n+cached), nil
		}, Success: func(message string) {
			if p.lang != i18n.Lang() {
				return
			}
			if view.byText == nil || view.lang != p.lang {
				*view = translations{lang: p.lang, byText: map[string]string{}}
			}
			maps.Copy(view.byText, result)
			view.original = false
			d.Tell(message)
		}}, ctx.Err()
	})
}
