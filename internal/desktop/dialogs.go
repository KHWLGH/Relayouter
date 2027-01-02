package desktop

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *desktop) EditText(title, field, value string, private bool, save func(string) error) {
	initial := value
	d.PromptSheet(&core.Sheet{Title: title, Dirty: func() bool { return value != initial }, Body: func(c *ui.Context) {
		e := widgets.Input(c, field, "", &value)
		if private {
			e.Password()
		}
	}, Apply: func(context.Context) (string, error) { return "", save(strings.TrimSpace(value)) }})
}

func (d *desktop) Showing(s *core.Sheet) bool { return d.Dialog == s }

type sheetParent struct {
	sheet  *core.Sheet
	cancel context.CancelFunc
}

func (p sheetParent) release() {
	if p.cancel != nil {
		p.cancel()
	}
	if p.sheet != nil && p.sheet.Dismiss != nil {
		p.sheet.Dismiss()
	}
}

func (d *desktop) clearParents() {
	for i := len(d.parents) - 1; i >= 0; i-- {
		d.parents[i].release()
	}
	d.parents = nil
}

type leaveAction int

const (
	leaveOne leaveAction = iota + 1
	leaveAll
	leaveApp
	submitChild
)

// Back only discards the top form. Closing the stack or quitting can also
// lose a draft behind a picker, preview or pending read.
func (d *desktop) confirmDiscard(action leaveAction) bool {
	s := d.Dialog
	if action == leaveApp && d.PendingProviderModels() {
		d.discard = action
		return true
	}
	if s == nil || s.Working && d.Saving {
		return false
	}
	dirty := action != submitChild && s.Dirty != nil && s.Dirty()
	if !dirty && action != leaveOne {
		parents := d.parents
		if action == submitChild && s.CommitsParent && len(parents) != 0 {
			parents = parents[:len(parents)-1]
		}
		for _, p := range parents {
			if p.sheet.Dirty != nil && p.sheet.Dirty() {
				dirty = true
				break
			}
		}
	}
	if dirty {
		d.discard = action
	}
	return dirty
}

func (d *desktop) leaveSheet(action leaveAction) {
	if d.Dialog == nil || d.Dialog.Working || d.confirmDiscard(action) {
		return
	}
	if action == leaveOne {
		d.backSheet()
	} else {
		d.PromptSheet(nil)
	}
}

func (d *desktop) discardDialog(c *ui.Context) {
	open := true
	action := d.discard
	ui.DialogBase(c.Key("discard"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .28))
		w, _ := c.Size()
		panel.Width(min(372, w-32)).Padding(22).Background(widgets.Paper).Radius(12)
		title, confirm := "放弃未保存的修改？", "放弃修改"
		if action == leaveApp {
			title = "放弃修改并退出 Relayouter？"
		} else if action == submitChild {
			title, confirm = "提交后将放弃上级面板的修改", "仍然提交"
		} else if action == leaveAll && len(d.parents) > 0 {
			title = "放弃修改并关闭所有面板？"
		}
		ui.Text(c, i18n.T(title)).FillWidth().Font(c.Theme().Font).FontSize(18).TextColor(widgets.Ink).FontWeight(650)
		widgets.Row(c, 40).MarginTop(20).Gap(10).Justify(ui.End).Children(func() {
			widgets.Button(c, confirm, false, func() {
				d.discard = 0
				if action == submitChild {
					d.submitSheet(d.Dialog)
					return
				}
				if action == leaveOne {
					d.backSheet()
					return
				}
				d.PromptSheet(nil)
				if action == leaveApp {
					d.DiscardProviderModels()
					d.Win.Update(mygo.App.Quit)
				}
			})
			widgets.Button(c, "继续编辑", true, func() { d.discard = 0 }).AutoFocus()
		})
	})
	if !open {
		d.discard = 0
	}
}

// Resuming an existing form must neither repeat Opened nor cancel its read.
func (d *desktop) backSheet() {
	if d.Dialog == nil || d.Dialog.Working {
		return
	}
	if len(d.parents) == 0 {
		d.PromptSheet(nil)
		return
	}
	sheetParent{d.Dialog, d.cancelSheet}.release()
	d.discard = 0
	d.loadingSheet = nil
	i := len(d.parents) - 1
	d.Dialog, d.cancelSheet = d.parents[i].sheet, d.parents[i].cancel
	d.parents[i] = sheetParent{}
	d.parents = d.parents[:i]
}

func (d *desktop) PromptSheet(s *core.Sheet) {
	d.Picker = widgets.UsagePicker{}
	if s != nil {
		if d.Dialog == s {
			return
		}
		for i, p := range d.parents {
			if p.sheet == s {
				for len(d.parents) > i && !d.Dialog.Working {
					d.backSheet()
				}
				return
			}
		}
	}
	prev := sheetParent{d.Dialog, d.cancelSheet}
	d.cancelSheet = nil
	if s != nil && s.Back && d.Dialog != nil && d.Dialog != d.loadingSheet && !d.Dialog.Working {
		d.parents = append(d.parents, prev)
	} else {
		prev.release()
		d.clearParents()
	}
	d.showSheet(s)
}

func (d *desktop) showSheet(s *core.Sheet) {
	d.loadingSheet = nil
	d.discard = 0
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
	d.PrepareWithProgress(title, nil, read)
}

func (d *desktop) PrepareWithProgress(title string, progress func(*ui.Context), read func(context.Context) (*core.Sheet, error)) {
	// A prepared child may return to an ordinary form or a browser
	// explicitly participating in navigation. Watchers are dismissed.
	s := d.Dialog
	back := s != nil && s != d.loadingSheet && s.Opened == nil && (s.Back || s.FullBody == nil && s.Dismiss == nil)
	if progress == nil {
		progress = func(c *ui.Context) { widgets.Pending(c, "正在读取…") }
	}
	pending := &core.Sheet{Back: back, Title: title, Body: progress, Progress: progress}
	d.PromptSheet(pending)
	d.readSheet(pending, read)
}

func (d *desktop) readSheet(pending *core.Sheet, read func(context.Context) (*core.Sheet, error)) {
	if d.Win == nil {
		return
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	d.loadingSheet = pending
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
			d.loadingSheet = nil
			if err != nil {
				cancel()
				pending.Dismiss = nil
				release()
				message := core.ErrorText(err)
				pending.Body = func(c *ui.Context) {
					widgets.DetailHeader(c, "alert", "读取失败", "", "")
					widgets.Paragraph(c, message)
					widgets.IconButton(c, "refresh", "重新加载", false, func() {
						pending.Body = pending.Progress
						d.readSheet(pending, read)
					}).MarginTop(12)
				}
				return
			}
			if form == nil {
				d.PromptSheet(nil)
				return
			}
			// A successful login form keeps watching the authorization
			// flow with this same context until the user closes the sheet.
			if !form.Back {
				d.clearParents()
			}
			d.cancelSheet = cancel
			d.showSheet(form)
		})
	}()
}

func (d *desktop) Confirm(title, explanation, verb string, apply func() error) {
	d.PromptSheet(core.Confirmation(title, explanation, verb, apply))
}

func (d *desktop) submitSheet(s *core.Sheet) {
	if d.Saving || d.Win == nil || s.Working || s.Apply == nil || d.Dialog != s || s.Problem() != "" {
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
		d.Win.Update(func() { d.finishSheet(s, value, err) })
	}()
}

func (d *desktop) finishSheet(s *core.Sheet, value string, err error) {
	s.Working = false
	d.finishSave(err)
	if d.Dialog != s || err == core.ErrPickerCanceled {
		return
	}
	if err != nil {
		s.Issue = core.ErrorText(err)
		return
	}
	if s.Next != nil {
		d.PromptSheet(s.Next())
		return
	}
	if s.Resume {
		d.backSheet()
	} else {
		d.PromptSheet(nil)
	}
	if s.Success != nil {
		s.Success(value)
	} else {
		d.SavedNotice(widgets.Fallback(s.Saved, "已保存"))
	}
	if !s.Transient {
		d.InvalidateRelated()
		d.FetchSection(true)
	}
}

func (d *desktop) renderDialog(c *ui.Context, h float32) {
	s := d.Dialog
	backOne := func() { d.leaveSheet(leaveOne) }
	open := true
	ui.DialogBase(c.Key(s), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .32))
		width := s.Width
		if width == 0 {
			width = 510
		}
		available, _ := c.Size()
		panel.Absolute().Right(0).Top(0).Height(h).Width(min(width, available)).PaddingX(26).Background(widgets.Paper).Font(widgets.Tokens.Font.En)

		nested := len(d.parents) > 0
		widgets.Row(c, 66).Gap(8).Children(func() {
			if nested {
				widgets.Quick(c, "prev", "返回上一级", backOne).Size(34, 34).Disabled(s.Working)
			}
			widgets.Tip(c, widgets.Flex(ui.Text(c, i18n.T(s.Title))).FontSize(22).TextColor(widgets.Ink).FontWeight(700).MaxLines(2).LineHeight(1.24), s.Title)
			widgets.Action(c, "关闭面板", func() { d.leaveSheet(leaveAll) }).Size(38, 38).Disabled(s.Working).Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(20, 20).TextColor(widgets.Ink)
			})
		})
		widgets.Rule(c)
		if s.FullBody != nil {
			s.FullBody(c)
			return
		}
		body := s.Body
		// Keep the form width fixed while leaving room for row highlights
		// on both sides and a separate hit area for the scrollbar.
		const right = widgets.SettingInset + widgets.ScrollGutter
		area := widgets.Scroll(c.Key(s.Working)).
			MarginLeft(-widgets.SettingInset).PaddingLeft(widgets.SettingInset).
			MarginRight(-right).PaddingRight(right)
		if s.Working {
			body = s.Progress
			if body == nil {
				body = func(c *ui.Context) {
					message := "正在处理…"
					if s.Submit == "" && s.Apply != nil && s.Next == nil {
						message = "正在保存…"
					}
					widgets.Pending(c, message)
				}
			}
		} else {
			area.TrackScroll(&s.Scroll)
		}
		area.Children(func() {
			ui.Column(c).FillWidth().PaddingTop(20).PaddingBottom(28).Shrink(0).Children(func() { body(c) })
		})
		problem := s.Problem()
		if !s.Working && s.Issue != "" {
			widgets.Row(c, 62).Gap(9).PaddingX(10).Radius(6).Background(widgets.Soft).MarginBottom(6).Children(func() {
				widgets.Icon(c, "alert", 18, widgets.Ink)
				widgets.Tip(c, widgets.Flex(ui.Text(c, i18n.T(s.Issue))).Font(c.Theme().Font).FontSize(14).TextColor(widgets.Ink).MaxLines(3).Selectable(), s.Issue)
				widgets.Quick(c, "close", "关闭提示", func() { s.Issue = "" })
			})
		}
		widgets.Rule(c)
		widgets.Row(c, 66).Gap(10).Justify(ui.End).Children(func() {
			if problem != "" {
				widgets.Icon(c, "details", 16, widgets.Body)
				widgets.Tip(c, widgets.Flex(ui.Text(c, i18n.T(problem))).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).MaxLines(3), problem)
			} else if !s.Working && s.Dirty != nil && s.Dirty() {
				widgets.Flex(widgets.Label(c, "未保存", 13, widgets.Body))
			}
			name := "取消"
			if s.Apply == nil && s.SubmitLocal == nil && s.Dismiss == nil {
				name = "完成"
				if nested {
					name = "返回"
				}
			}
			widgets.Button(c, name, false, backOne).Disabled(s.Working).Shrink(0)
			disabled := s.Working || problem != ""
			if s.SubmitLocal != nil {
				widgets.Button(c, s.Submit, !disabled, func() {
					if d.Dialog == s && !s.Working && s.Problem() == "" {
						s.SubmitLocal()
					}
				}).Disabled(disabled).Shrink(0)
			} else if s.Apply != nil {
				disabled = disabled || d.Saving
				submit := func() {
					if d.Dialog != s || d.Saving || s.Working || s.Problem() != "" {
						return
					}
					// A successful independent child edit closes the whole
					// stack. Its parent's changes are not part of that write.
					if !s.Resume && s.Next == nil && d.confirmDiscard(submitChild) {
						return
					}
					d.submitSheet(s)
				}
				save := widgets.Button(c, widgets.Fallback(s.Submit, "保存"), !disabled, submit).Disabled(disabled).Shrink(0)
				// Only the standard Save action owns Ctrl+S. Dedicated
				// actions such as key rotation require an explicit click.
				if !disabled && s.Dirty != nil && s.Submit == "" {
					widgets.Tip(c, save, "Ctrl+S")
					if d.discard == 0 && panel.OverlayShortcut(ui.Cmd, ui.KeyS) && !c.ShortcutRepeated() {
						submit()
					}
				}
			}
		})
	})
	if d.discard != 0 {
		d.discardDialog(c)
	} else if !open && d.Dialog == s {
		backOne()
	}
}
