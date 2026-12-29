package desktop

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *desktop) EditText(title, field, value string, private bool, save func(string) error) {
	d.PromptSheet(&core.Sheet{Title: title, Body: func(c *ui.Context) {
		e := widgets.Input(c, field, "", &value)
		if private {
			e.Password()
		}
	}, Apply: func(context.Context) (string, error) { return "", save(strings.TrimSpace(value)) }})
}

func (d *desktop) Showing(s *core.Sheet) bool { return d.Dialog == s }

func (d *desktop) PromptSheet(s *core.Sheet) {
	d.Picker = widgets.UsagePicker{}
	if d.cancelSheet != nil {
		d.cancelSheet()
		d.cancelSheet = nil
	}
	if prev := d.Dialog; prev != nil && prev.Dismiss != nil {
		prev.Dismiss()
	}
	d.showSheet(s)
}

func (d *desktop) showSheet(s *core.Sheet) {
	d.Dialog = s
	if s == nil {
		return
	}
	// A notice from the previous action can cover the new form's footer.
	d.Expires = time.Time{}
	if s.Opened != nil {
		s.Opened()
	}
}

// Read a single editor's choices only when it opens. Closing it revokes
// ownership of the result, even if another editor is opened immediately.
func (d *desktop) Prepare(title string, read func(context.Context) (*core.Sheet, error)) {
	pending := &core.Sheet{Title: title, Body: func(c *ui.Context) { widgets.Empty(c, "正在读取…") }}
	d.PromptSheet(pending)
	if d.Win == nil {
		return
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	pending.Dismiss = cancel
	go func() {
		form, err := read(ctx)
		release := func() {
			if form != nil && form.Dismiss != nil {
				form.Dismiss()
			}
		}
		if ctx.Err() != nil {
			release()
			return
		}
		d.Win.Update(func() {
			if ctx.Err() != nil || d.Dialog != pending {
				release()
				return
			}
			if err != nil {
				cancel()
				pending.Dismiss = nil
				release()
				message := core.ErrorText(err)
				pending.Body = func(c *ui.Context) {
					widgets.Paragraph(c, message)
					widgets.Button(c, "重新加载", false, func() { d.Prepare(title, read) }).MarginTop(12)
				}
				return
			}
			if form == nil {
				d.PromptSheet(nil)
				return
			}
			// A successful login form keeps watching the authorization
			// flow with this same context until the user closes the sheet.
			d.cancelSheet = cancel
			d.showSheet(form)
		})
	}()
}

func (d *desktop) Confirm(title, explanation, verb string, apply func() error) {
	d.PromptSheet(core.Confirmation(title, explanation, verb, apply))
}

func (d *desktop) submitSheet(s *core.Sheet) {
	if d.Saving || d.Win == nil || s.Working || s.Apply == nil || d.Dialog != s {
		return
	}
	d.Saving = true
	s.Working = true
	s.Issue = ""
	go func() {
		value, err := s.Apply(d.Ctx)
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.Saving = false
			s.Working = false
			if d.Dialog != s {
				return
			}
			if err != nil {
				s.Issue = core.ErrorText(err)
				return
			}
			d.PromptSheet(nil)
			if s.Success != nil {
				s.Success(value)
			} else {
				d.Tell("已保存")
			}
			if !s.Transient {
				d.InvalidateRelated()
				d.FetchSection(true)
			}
		})
	}()
}

func (d *desktop) renderDialog(c *ui.Context, h float32) {
	s := d.Dialog
	open := true
	ui.DialogBase(c.Key(s.Title), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .32))
		width := s.Width
		if width == 0 {
			width = 510
		}
		available, _ := c.Size()
		panel.Absolute().Right(0).Top(0).Height(h).Width(min(width, available)).PaddingX(26).Background(widgets.Paper).Font(widgets.Tokens.Font.En)
		widgets.Row(c, 66).Children(func() {
			widgets.Flex(widgets.Label(c, s.Title, 24, widgets.Ink)).FontWeight(700)
			widgets.Action(c, "关闭面板", func() { d.PromptSheet(nil) }).Size(38, 38).Disabled(s.Working).Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(20, 20).TextColor(widgets.Ink)
			})
		})
		widgets.Rule(c)
		if s.FullBody != nil {
			s.FullBody(c)
			return
		}
		widgets.ScrollPage(c, "form", func() {
			ui.Box(c).Height(20)
			if s.Working {
				widgets.Empty(c, "正在处理…")
				return
			}
			s.Body(c)
		})
		if s.Issue != "" {
			widgets.Paragraph(c, s.Issue)
		}
		widgets.Rule(c)
		widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
			name := "取消"
			if s.Apply == nil && s.SubmitLocal == nil && s.Dismiss == nil {
				name = "完成"
			}
			widgets.Button(c, name, false, func() { d.PromptSheet(nil) }).Disabled(s.Working)
			if s.SubmitLocal != nil {
				widgets.Button(c, s.Submit, true, s.SubmitLocal)
			} else if s.Apply != nil {
				widgets.Button(c, widgets.Fallback(s.Submit, "保存"), true, func() { d.submitSheet(s) }).Disabled(d.Saving || s.Working)
			}
		})
	})
	if !open && !s.Working && d.Dialog == s {
		d.PromptSheet(nil)
	}
}
