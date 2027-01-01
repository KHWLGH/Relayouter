package connections

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type providerDetectPanel struct {
	open             bool
	model, requested string
	draft            *providerEditor
	cancel           context.CancelFunc
	done             <-chan detectReport
	report           detectReport
}

func (s *providerDetectPanel) clear() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = providerDetectPanel{open: s.open, model: s.model}
}

func (s *providerDetectPanel) start(parent context.Context, window ui.Services, v *providerEditor, each bool) {
	s.clear()
	ctx, cancel := context.WithCancel(parent)
	draft, model := v.detectDraft(), s.model
	done := make(chan detectReport, 1)
	s.draft, s.requested, s.cancel, s.done = draft, model, cancel, done
	go func() {
		defer cancel()
		defer close(done)
		report, err := draft.detect(ctx, model, each)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			report.note = core.ErrorText(err)
		}
		done <- report
		window.Invalidate()
	}()
}

// The worker only owns its channel. Collapse, changing preset or replacing
// the form discards the receiver, including a result already waiting on it.
func (s *providerDetectPanel) poll(v *providerEditor) {
	if s.draft == nil {
		return
	}
	if s.requested != s.model || !v.matchesDetect(s.draft) {
		s.clear()
		return
	}
	select {
	case report, ok := <-s.done:
		if !ok {
			s.clear()
			return
		}
		s.report = report
		s.cancel, s.done = nil, nil
	default:
	}
}

func (d *Manager) providerDetect(c *ui.Context, form *core.Sheet, v *providerEditor) {
	if form.Working || !v.canDetect() {
		return
	}
	panel := ui.Column(c.Key(v)).FillWidth().Shrink(0)
	v.target.reveal(c, "协议探测", panel)
	s := ui.Local(panel, "detect", func() providerDetectPanel { return providerDetectPanel{} })
	s.poll(v)
	panel.OnUnmount(s.clear).Children(func() {
		verb := "展开"
		if s.open {
			verb = "收起"
		}
		note := "发送最小请求，可能计费"
		if s.done != nil {
			note = "探测中…"
		} else if !v.adding && v.before.Key != "" {
			note = "使用已保存的密钥，可能计费"
		}
		widgets.SheetAction(c, "协议探测", func() {
			s.clear()
			s.open = !s.open
		}, func() {
			widgets.Label(c, "协议探测", 14, widgets.Ink).FontWeight(600)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, note, 12, widgets.Body)), note)
			widgets.Label(c, verb, 13, widgets.Ink)
		})
		if !s.open {
			return
		}
		window := c.Services()
		widgets.Row(c, 40).Gap(6).Children(func() {
			hint := "模型 ID，逗号分隔，留空自动选择"
			if v.baseAPI == "decide" {
				hint = "System One 模型，留空使用默认值"
			}
			input := widgets.Flex(providerInput(c, "探测模型", hint, &s.model))
			if v.iconSecret(s.model) {
				input.Password().AccessHidden(true)
			}
			if s.done != nil {
				widgets.Button(c, "取消探测", false, s.clear)
				return
			}
			widgets.Button(c, "开始探测", false, func() { s.start(d.Ctx, window, v, false) })
			if v.baseAPI != "decide" {
				widgets.Tip(c, widgets.Button(c, "逐个探测", false, func() {
					s.start(d.Ctx, window, v, true)
				}), "探测逗号分隔的模型，留空使用已选模型")
			}
		})
		if s.report.note != "" {
			providerHint(c, s.report.note)
		}
		if len(s.report.apis) > 0 {
			s.results(c, v)
		}
		ui.Box(c).Height(6)
	})
}

func (s *providerDetectPanel) results(c *ui.Context, v *providerEditor) {
	passed, selected := 0, 0
	var names []string
	for i := range s.report.apis {
		r := &s.report.apis[i]
		name := widgets.NameOf(providerAPIs, r.api)
		names = append(names, name)
		if r.ok {
			passed++
			if r.selected {
				selected++
			}
		}
		widgets.Row(c.Key(r.api), 30).Gap(6).Children(func() {
			ui.Checkbox(c, &r.selected, "").Disabled(!r.ok).Label(i18n.T("采用") + " " + name)
			widgets.Label(c, name, 13, widgets.Ink).Width(82)
			widgets.Label(c, r.status, 13, widgets.Body).Width(64)
			if len(s.report.models) == 0 {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, r.model, 12, widgets.Body)), r.model)
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, r.base, 12, widgets.Body)).Grow(1.6), r.base)
		})
	}
	if n := len(s.report.models); n > 0 {
		row := func(model string, cells []string) {
			widgets.Row(c, 26).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, model, 12, widgets.Ink)), model)
				for _, cell := range cells {
					widgets.Label(c, cell, 12, widgets.Body).Width(72)
				}
			})
		}
		ui.Column(c).FillWidth().PaddingRight(widgets.ScrollGutter).Children(func() { row("模型", names) })
		ui.List(c.Key("逐个探测结果"), nil, n, func(i int) {
			model := s.report.models[i]
			row(model.id, model.status)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(float32(min(4, n) * 26)).Shrink(0)
	}
	if passed == 0 {
		providerHint(c, "没有协议通过，请检查地址、密钥和模型 ID")
		return
	}
	widgets.Row(c, 38).Gap(6).Children(func() {
		widgets.Flex(widgets.Label(c, fmt.Sprintf("%d 个协议通过，已选 %d 个", passed, selected), 13, widgets.Body))
		widgets.Button(c, "采用所选地址", false, func() {
			s.poll(v)
			if s.draft == nil {
				return
			}
			err := v.adoptDetected(s.draft, s.report.apis)
			s.clear()
			s.report.note = "已填入草稿，保存后生效"
			if err != nil {
				s.report.note = core.ErrorText(err)
			}
		}).Disabled(selected == 0)
	})
}
