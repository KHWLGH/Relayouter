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
				e.Host.PromptSheet(e.optionParent)
				return
			}
			if rows[0].initial != rows[0].value {
				draft.stagePreferences(rows)
			}
			e.Host.PromptSheet(e.form)
		}
		return s, ctx.Err()
	})
}

func (e modelEditor) editDraftLimit(id string, output bool) {
	title := "上下文窗口"
	if output {
		title = "最大输出"
	}
	e.draftOption(id, title, func(_ *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		dst := &row.value.window
		if output {
			dst = &row.value.output
		}
		text := ""
		if *dst > 0 {
			text = strconv.Itoa(*dst)
		}
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), id)
			widgets.Input(c, title, "Token 数，支持 128k、1m，留空恢复默认", &text).Label(i18n.T(title) + " " + id)
		}}, func() error {
			raw := strings.TrimSpace(text)
			if raw == "" {
				*dst = 0
				return nil
			}
			n, err := provider.ParseTokens(raw)
			if err != nil || n < 1 {
				return errors.New("请填写正数或留空恢复默认")
			}
			*dst = n
			return nil
		}, nil
	})
}

func (e modelEditor) resetDraftOptions(id string) {
	const title = "重置单模型设置"
	e.draftOption(id, title, func(_ *provider.Provider, _ *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), id)
			widgets.Paragraph(c, "清除该模型的别名、协议、能力、关联、推理、上下文和输出上限、价格、代理和请求参数。保留模型 ID 映射、用途和勾选状态。保存前可以撤销。")
		}}, func() error { row.value = modelOverrides{}; return nil }, nil
	})
}
