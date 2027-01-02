package connections

import (
	"context"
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

// All single-model sheets share the same parent draft, including Add
// Provider. Opening a second option must preserve the first option's
// original baseline for conflict detection and for Undo.
func (e modelEditor) draftOption(id, title string, build draftOptionBuilder) {
	draft, rev := e.draft, e.draft.revision
	view := draft.view
	var proposed *provider.Provider
	if e.creating != nil {
		p, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		p.ID = ""
		proposed = &p
	}
	e.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, cfg := proposed, &settings.Settings{}
		if live == nil {
			var err error
			if live, err = draft.base.currentModels(ctx); err != nil {
				return nil, err
			}
			if cfg, err = settings.RefChecked(); err != nil {
				return nil, err
			}
		}
		rows := preferenceRows(view, cfg, id)
		if e.optionRow != nil && e.optionRow.model.ID == id {
			rows = []preferenceRow{*e.optionRow}
			rows[0].initial = rows[0].value
		}
		if id == "" || len(rows) != 1 {
			return nil, core.ErrChanged
		}
		prepareCapabilities(live, draft.fetched, rows)
		s, apply, err := build(live, cfg, &rows[0])
		if err != nil {
			return nil, err
		}
		s.Back, s.Transient = true, true
		if apply == nil {
			return s, ctx.Err()
		}
		s.Submit = "应用到草稿"
		s.SubmitLocal = func() {
			if e.draft != draft || draft.revision != rev ||
				e.form == nil && e.modelPanels[e.info.ID] != e.providerModelPanel ||
				e.creating != nil && e.creating.modelPanel != e.providerModelPanel {
				s.Issue = core.ErrChanged.Error()
				return
			}
			if s.Validate != nil {
				if issue := s.Validate(); issue != "" {
					s.Issue = issue
					return
				}
			}
			if err := apply(); err != nil {
				s.Issue = core.ErrorText(err)
				return
			}
			if e.optionRow != nil {
				if e.optionRow.value != rows[0].initial {
					s.Issue = core.ErrChanged.Error()
					return
				}
				e.optionRow.value = rows[0].value
				e.optionRow.limits = rows[0].limits
				e.Host.PromptSheet(e.optionParent)
				return
			}
			if rows[0].initial != rows[0].value {
				draft.stagePreferences(rows)
			}
			e.Host.PromptSheet(e.form)
		}
		// A menu choice has already supplied the value.
		if s.Body == nil && s.FullBody == nil {
			s.Opened = s.SubmitLocal
		}
		return s, ctx.Err()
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
			widgets.Paragraph(c, "清除该模型的别名、协议、能力、关联、推理、上下文和输出上限、价格、代理和请求参数。保留模型 ID 映射、用途和勾选状态。保存前可以撤销。")
			if original != "" {
				pending := e.pending() || e.optionParent != nil && e.optionParent.Dirty != nil && e.optionParent.Dirty()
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
			return nil
		}, nil
	})
}
