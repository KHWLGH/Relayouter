package connections

import (
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type draftOptionBuilder func(*provider.Provider, *settings.Settings, *preferenceRow) (*core.Sheet, func() error, error)

// An option opened from Model Settings edits its row there. A standalone
// option saves immediately, unless the provider has yet to be created.
func (e modelEditor) draftOption(id, title string, build draftOptionBuilder) {
	e.preparePreferences(id, title, func(live *provider.Provider, cfg *settings.Settings, rows []preferenceRow) (*core.Sheet, error) {
		if id == "" || len(rows) != 1 {
			return nil, core.ErrChanged
		}
		s, apply, err := build(live, cfg, &rows[0])
		if err != nil {
			return nil, err
		}
		s.Back = true
		if apply == nil {
			return s, nil
		}
		if e.optionRow != nil {
			s.Submit, s.Transient = "完成", true
			s.SubmitLocal = func() {
				if e.optionRow.value != rows[0].initial {
					s.Issue = core.ErrChanged.Error()
					return
				}
				if s.Issue = s.Problem(); s.Issue != "" {
					return
				}
				if err := apply(); err != nil {
					s.Issue = core.ErrorText(err)
					return
				}
				e.optionRow.value = rows[0].value
				e.optionRow.limits = rows[0].limits
				e.optionRow.reenabled = rows[0].reenabled
				e.Host.PromptSheet(e.optionParent)
			}
			return s, nil
		}
		change := func(next *providerModelDraft) error {
			if err := apply(); err != nil {
				return err
			}
			next.stagePreferences(rows)
			return nil
		}
		if s.Body == nil && s.FullBody == nil {
			e.applyModelShortcut(s, change)
		} else {
			e.applyModelSheet(s, change)
		}
		return s, nil
	})
}

func (e modelEditor) quickOptions(menu *ui.Menu, id string, busy bool) {
	p := e.draft.view
	st := p.modelState
	ref := p.ID + "/" + id
	protocols := st.protocols
	api, images := st.apis[ref], imageOverride(st.images, ref)
	if e.creating != nil {
		api, images = "", ""
		if live, err := e.creating.proposedProvider(false); err == nil {
			protocols = modelProtocolOptions(&live)
		}
	}
	if change, ok := p.preferences[id]; ok {
		api, images = change.after.api, change.after.images
	}
	decides := st.tests.decisions[id] || api == string(provider.DecideAPI)
	if (len(protocols) > 1 || api != "") && (!decides || api == string(provider.DecideAPI)) {
		name := widgets.NameOf(protocols, api)
		menu.Submenu(i18n.T("模型 API 协议")+" · "+i18n.T(name), func(sub *ui.Menu) {
			for _, opt := range protocols {
				if sub.Item(i18n.T(opt.Name)).Checked(opt.Value == api).Chosen() && opt.Value != api {
					e.quickOption(id, "模型 API 协议", opt.Value)
				}
			}
		}).Disabled(busy)
	}
	if decides {
		return
	}
	own := st.presentation[id].images
	on := images == "on" || images == "" && own
	if menu.Item(i18n.T("图片输入")).Checked(on).Disabled(busy).Chosen() {
		value := ""
		if on && own {
			value = "off"
		} else if !on && !own {
			value = "on"
		}
		e.quickOption(id, "图片输入", value)
	}
}

func (e modelEditor) quickOption(id, title, value string) {
	e.draftOption(id, title, func(_ *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		return &core.Sheet{Title: title}, func() error {
			if title == "图片输入" {
				row.value.images = value
			} else {
				row.value.api = value
			}
			return nil
		}, nil
	})
}

func parseModelLimit(text string) (int, error) {
	raw := strings.TrimSpace(text)
	if raw == "" {
		return 0, nil
	}
	n, err := provider.ParseTokens(raw)
	if err != nil || n < 1 {
		return 0, errors.New("请填写正数或留空恢复默认")
	}
	return n, nil
}

func (e modelEditor) editDraftLimit(id string, output bool) {
	title := "上下文窗口"
	if output {
		title = "最大输出"
	}
	e.draftOption(id, title, func(_ *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		dst := &row.value.window
		input := &row.limits[0]
		if output {
			dst = &row.value.output
			input = &row.limits[1]
		}
		text := input.text
		if text == "" && *dst > 0 {
			text = strconv.Itoa(*dst)
		}
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), id)
			widgets.Input(c, title, "Token 数，支持 128k、1m，留空恢复默认", &text).Label(i18n.T(title) + " " + id)
		}}, func() error {
			n, err := parseModelLimit(text)
			if err != nil {
				return err
			}
			*dst = n
			*input = modelLimitInput{text: text, number: n}
			return nil
		}, nil
	})
}

func (e modelEditor) resetDraftOptions(id string) {
	const title = "重置单模型设置"
	e.draftOption(id, title, func(live *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		original := ""
		if e.creating == nil {
			original = live.ModelIDs()[id]
		}
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), id)
			widgets.Paragraph(c, "清除该模型的别名、协议、能力、关联、推理、上下文和输出上限、价格、代理和请求参数。保留模型 ID 映射、用途和勾选状态。")
			if original != "" {
				pending := e.optionParent != nil && e.optionParent.Dirty != nil && e.optionParent.Dirty()
				if pending {
					widgets.Paragraph(c, "请先保存或取消模型修改，再单独恢复原始 ID。")
				} else {
					widgets.Paragraph(c, "恢复 ID 会迁移 Agent 和路由引用，需单独确认。")
				}
				widgets.SheetLink(c, "单独恢复原始 ID", original, func() {
					e.openModelMapping(e.draft.base, row.model, true)
				}).Disabled(pending || e.busy)
			}
		}}, func() error {
			row.value = modelOverrides{}
			row.limits = [2]modelLimitInput{}
			row.reenabled = false
			return nil
		}, nil
	})
}
