package connections

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (e modelEditor) canEditKind() bool {
	if e.creating != nil && e.draft.fetched == nil {
		p := e.mediaTarget()
		return p.MarksKinds()
	}
	return e.draft.view.marksKinds
}

func (e modelEditor) editModelKind(id string) {
	draft, revision := e.draft, e.draft.revision
	panel := e.modelPanels[e.info.ID]
	e.kindSheet(id, draft.view.media.currentKind(id), e.form, func(next string) error {
		if draft != e.draft || revision != draft.revision || panel != nil && panel != e.modelPanels[e.info.ID] ||
			!e.canEditKind() || !slices.ContainsFunc(draft.view.AllModels, func(m widgets.Item) bool { return m.ID == id }) {
			return core.ErrChanged
		}
		draft.view.media.marksKinds = true
		draft.view.media.setKind(id, next)
		draft.revision++
		return nil
	})
}

func (e modelEditor) kindSheet(id, initial string, parent *core.Sheet, apply func(string) error) {
	kind := initial
	s := &core.Sheet{Title: "模型用途", Submit: "应用到草稿", Back: true, Transient: true}
	s.Dirty = func() bool { return kind != initial }
	s.Body = func(c *ui.Context) {
		widgets.RawKeyValue(c, i18n.T("模型"), id)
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
	}
	s.SubmitLocal = func() {
		if s.Dirty() {
			if err := apply(kind); err != nil {
				s.Issue = core.ErrorText(err)
				return
			}
		}
		e.Host.PromptSheet(parent)
	}
	e.Host.PromptSheet(s)
}

func (v *mediaSheet) testable(kind string) bool {
	switch kind {
	case provider.KindImage:
		return true
	case catalog.ServesEmbedding, catalog.ServesRerank:
		return !v.editor.info.IsSubscription()
	}
	return false
}

// TestModels does not consult ModelKinds when selecting an endpoint.
// The opposite is also possible: a hand-entered image ID in a chat list
// can generate a billable image. Require an explicit media test for both.
func (m providerMedia) skipChatTest(id string) bool {
	if mediaOutput(m.currentKind(id)) || catalog.ImagesAPI(id) || catalog.FilmsID(id) || catalog.ServesOf(id) != "" {
		return true
	}
	for kind := range m.groups {
		if kind != gateway.KindDecision && m.has(kind, id) {
			return true
		}
	}
	return false
}

func (v *mediaSheet) test(key mediaKey, kind string) {
	e := v.editor
	if _, pending := v.kinds[key.id]; pending && kind == provider.KindImage && !catalog.ImagesAPI(key.id) {
		v.sheet.Issue = "请先保存模型列表，再测试此模型。"
		return
	}
	var proposed *provider.Provider
	if e.creating != nil {
		p, err := e.creating.proposedProvider(false)
		if err != nil {
			v.sheet.Issue = core.ErrorText(err)
			return
		}
		if e.draft.fetched != nil && e.draft.newTarget != modelTargetDigest(&p) {
			v.sheet.Issue = core.ErrChanged.Error()
			return
		}
		p.ID = ""
		proposed = &p
	}
	base := e.draft.base
	e.Host.PromptSheet(&core.Sheet{
		Title: "测试模型", Submit: "发送测试", Back: true, Transient: true,
		Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), key.id)
			for _, option := range mediaKinds {
				if option.kind == kind {
					widgets.KeyValue(c, "模型用途", option.title)
				}
			}
			if kind == provider.KindImage {
				widgets.Paragraph(c, "测试会请求生成一张图片。若图像接口不支持此模型，Magpie 可能改用聊天接口重试。请求可能产生费用，关闭面板可取消。")
			} else {
				widgets.Paragraph(c, "测试会发送实际请求，可能产生用量费用。关闭面板可取消。")
			}
		},
		SubmitLocal: func() {
			e.Host.Prepare("测试模型", func(ctx context.Context) (*core.Sheet, error) {
				p := proposed
				if p == nil {
					var err error
					p, err = base.currentModels(ctx)
					if err != nil {
						return nil, err
					}
				}
				check, err := checkMediaModel(ctx, p, kind, key.id)
				if err != nil {
					return nil, err
				}
				return &core.Sheet{Title: "模型测试结果", Back: true, Transient: true, Submit: "返回", Body: func(c *ui.Context) {
					// Only the UI thread should publish the result to this sheet.
					if v.checks == nil {
						v.checks = make(map[mediaKey]modelCheck)
					}
					v.checks[key] = check
					widgets.RawKeyValue(c, key.id, i18n.T(check.summary))
				}, SubmitLocal: func() { e.Host.PromptSheet(v.sheet) }}, ctx.Err()
			})
		},
	})
}

// TestModels chooses the images API by provider and ID, independently
// of ModelKinds. An opaque ID tagged Image in a draft would otherwise
// receive an ordinary chat test, even after saving the custom purpose.
func probesImages(p *provider.Provider, id string) bool {
	if p.Account != nil && p.Account.Agent == "codex" {
		return p.Base(provider.Responses) != "" && strings.HasPrefix(id, "gpt-image-")
	}
	if p.Chat == "" || !slices.Contains(p.Speaks(), provider.Chat) {
		return false
	}
	if p.IsCloudflareAI() {
		takes, _ := p.DrawsOnCloudflare(id)
		return takes != ""
	}
	if p.Account != nil {
		return p.Account.Agent == "copilot" && slices.ContainsFunc(catalog.LiveDrawersShared(p.ID), func(m catalog.Model) bool { return m.ID == id })
	}
	return catalog.ImagesAPI(id)
}

// Only expose the media probes implemented by Magpie. In particular an
// opaque embedding ID from an unsaved list is not yet known to TestModels,
// which would otherwise send a chat completion to the wrong endpoint.
func checkMediaModel(ctx context.Context, p *provider.Provider, kind, id string) (modelCheck, error) {
	unsupported := errors.New("此供应商不支持逐个模型发送测试请求")
	if p.ModelTest() != "" || id == "" || id == "*" || p.DecidesModel(id) || provider.DisabledPattern()(p.ID, id) != "" {
		return modelCheck{}, unsupported
	}
	switch kind {
	case provider.KindImage:
		if !probesImages(p, id) {
			return modelCheck{}, errors.New("无法确认此模型的图像生成接口，未发送测试请求。")
		}
	case catalog.ServesEmbedding, catalog.ServesRerank:
		if p.Account != nil || p.OpenAIBase() == "" || probesImages(p, id) {
			return modelCheck{}, unsupported
		}
		if catalog.ServesOf(id) != kind && !slices.ContainsFunc(gateway.RetrievalModels(*p, kind), func(m catalog.Model) bool { return m.ID == id }) {
			return modelCheck{}, errors.New("请先保存模型列表，再测试此模型。")
		}
	default:
		return modelCheck{}, unsupported
	}
	run, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	checks, err := probeModelGroup(run, p, []widgets.NamedValue{{}}, []string{id})
	if err != nil {
		return modelCheck{}, err
	}
	return checks[0], ctx.Err()
}
