package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type Dataset[T any] struct {
	Data        *T
	Busy, Stale bool
	Issue       string
	Stop        context.CancelFunc
}

// A tab keeps its last good view during a refresh. Interrupting a different
// selection drops its callback even when the underlying reader can't cancel.
func LoadData[T any](d *Runtime, target *Dataset[T], force bool, read func(context.Context) (*T, error)) {
	if d.Win == nil {
		return
	}
	if !force && (target.Busy || target.Data != nil && !target.Stale) {
		return
	}
	target.Stale = false
	if target.Stop != nil {
		target.Stop()
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	target.Stop = cancel
	target.Busy = true
	target.Issue = ""
	go func() {
		data, err := read(ctx)
		if ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			target.Busy = false
			if err != nil {
				target.Issue = ErrorText(err)
				return
			}
			target.Data = data
		})
	}()
}

func DiscardData[T any](s *Dataset[T]) {
	if s.Stop != nil {
		s.Stop()
	}
	*s = Dataset[T]{}
}

func ErrorText(err error) string {
	if err == nil {
		return ""
	}
	s := []rune(strings.Join(strings.Fields(redact.Scrub(err.Error())), " "))
	if len(s) > 210 {
		return string(s[:210]) + "…"
	}
	return string(s)
}

func ShowData[T any](reload func(), c *ui.Context, target *Dataset[T], render func(*ui.Context, *T)) {
	if target.Issue != "" {
		widgets.Row(c, 56).Gap(10).PaddingX(12).Background(widgets.Soft).Children(func() {
			widgets.Icon(c, "alert", 17, widgets.Ink)
			widgets.Tip(c, widgets.Flex(ui.Text(c, i18n.T(target.Issue))).Font(c.Theme().Font).TextColor(widgets.Ink).FontSize(14).MaxLines(2), target.Issue)
			widgets.IconButton(c, "refresh", "重试", false, reload).Shrink(0)
		})
	}
	if target.Busy && target.Data == nil {
		widgets.Pending(c, "正在读取本机数据…")
	}
	if target.Data != nil {
		render(c, target.Data)
	}
}

type Collection struct {
	Selected, Search string
	SearchTip        string
	FocusSearch      bool
	CategoryIcons    bool
	Mark             func(string) string
	Lists            ui.ListState
	Revealed         string
}

func (d *Runtime) CollectionWidth() float32 {
	return min(232, max(152, d.ContentWidth*.255))
}

func (d *Runtime) DetailWidth() float32 {
	return d.ContentWidth - d.CollectionWidth() - widgets.PaneGap(d.ContentWidth)
}

func (d *Runtime) Split(c *ui.Context, menu *Collection, title string, items []widgets.Item, selectRow func(string), detail func(string)) {
	d.SplitFiltered(c, menu, title, func(query string) []widgets.Item {
		if query == "" {
			return items
		}
		var filtered []widgets.Item
		for _, e := range items {
			if widgets.Matches(query, e.Name, e.Note, e.ID) {
				filtered = append(filtered, e)
			}
		}
		return filtered
	}, selectRow, func(id string) {
		if id != "" {
			detail(id)
		} else if len(items) == 0 {
			widgets.Empty(c, "尚未添加"+title)
		}
	})
}

func (d *Runtime) SplitFiltered(c *ui.Context, menu *Collection, title string, filter func(string) []widgets.Item, selectRow func(string), detail func(string)) {
	d.splitPane(c, menu, title, d.CollectionWidth(), func() []widgets.Item {
		filtered := filter(menu.Search)
		widgets.Row(c, 30).Gap(4).Children(func() {
			field := widgets.Flex(menu.searchInput(c, title, "搜索"+title))
			// Some directories open a new page on selection. Keep their
			// navigation explicit while the search field is being edited.
			if selectRow == nil {
				index := slices.IndexFunc(filtered, func(item widgets.Item) bool { return item.ID == menu.Selected })
				menu.SearchKeys(field, filtered, max(0, index), func(id string) { menu.Selected = id })
			}
			widgets.Tip(c, field, menu.SearchTip)
			if menu.Search != "" && len(filtered) > 0 {
				widgets.Quick(c, "close", "清除"+title+"搜索", menu.ClearSearch)
			}
		})
		if menu.Search != "" && len(filtered) == 0 {
			widgets.Empty(c, "暂无匹配的"+title)
		}
		return filtered
	}, selectRow, detail)
}

func (m *Collection) ClearSearch() {
	m.Search, m.Revealed = "", ""
	m.FocusSearch = true
	m.Lists.ScrollTo(0, ui.Start)
}

func (m *Collection) SearchKeys(field ui.Element, items []widgets.Item, index int, choose func(string)) {
	if index > 0 {
		field.OnShortcut(0, ui.KeyUp, func() { choose(items[index-1].ID) })
	}
	if index+1 < len(items) {
		field.OnShortcut(0, ui.KeyDown, func() { choose(items[index+1].ID) })
	}
	if m.Search != "" {
		field.OnShortcut(0, ui.KeyEscape, m.ClearSearch).OnSubmit(func() {
			if len(items) != 0 {
				choose(items[index].ID)
				m.ClearSearch()
			}
		})
	}
}

func (m *Collection) searchInput(c *ui.Context, title, hint string) ui.Element {
	field := widgets.SearchField(c, "搜索"+title, &m.Search, hint).Label(i18n.T("搜索" + title))
	if m.FocusSearch {
		m.FocusSearch = false
		field.Focus()
	}
	return field
}

// SplitPaged leaves filtering to the data source. The field stays mounted
// while a new page loads, including when the previous query matched nothing.
func (d *Runtime) SplitPaged(c *ui.Context, menu *Collection, title, hint string, items []widgets.Item, search func(), detail func(string)) {
	d.splitPane(c, menu, title, d.CollectionWidth(), func() []widgets.Item {
		placeholder := hint
		if widgets.LabelWidth(c, hint)+24 > d.CollectionWidth() {
			placeholder = "搜索"
		}
		widgets.Tip(c, menu.searchInput(c, title, placeholder).OnChange(search), hint)
		return items
	}, nil, detail)
}

func (d *Runtime) splitPane(c *ui.Context, menu *Collection, title string, width float32, filters func() []widgets.Item, selectRow func(string), detail func(string)) {
	ui.Row(c.Key(title)).FillWidth().MinHeight(0).Grow(1).Basis(0).AlignItems(ui.Stretch).Gap(widgets.PaneGap(d.ContentWidth)).Children(func() {
		chosen := ""
		ui.Column(c).Width(width).PaddingY(8).Gap(10).Children(func() {
			filtered := filters()
			if len(filtered) == 0 {
				return
			}
			chosen = filtered[0].ID
			if menu.Selected != "" {
				for i, e := range filtered {
					if e.ID != menu.Selected {
						continue
					}
					chosen = e.ID
					if menu.Revealed != e.ID {
						menu.Lists.ScrollIntoView(i)
						menu.Revealed = e.ID
					}
					break
				}
			}
			widgets.List(c.Key(menu.Search), &menu.Lists, len(filtered), func(i int) {
				e := filtered[i]
				active := chosen == e.ID
				height := float32(49)
				if menu.Mark != nil {
					height = 54
					nameWidth, _ := c.MeasureText(0, ui.Span{Text: e.Name, Size: 14, Weight: 650, Font: widgets.Tokens.Font.En})
					if nameWidth > width-50-widgets.ScrollGutter {
						height = 68
					}
				} else if menu.CategoryIcons {
					height = 36
					nameWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(e.Name), Size: 13, Weight: 600, Font: widgets.Tokens.Font.En})
					numberWidth, _ := c.MeasureText(0, ui.Span{Text: e.Note, Size: 12, Font: widgets.Tokens.Font.En})
					if nameWidth+numberWidth > width-45-widgets.ScrollGutter {
						height = 46
					}
				}
				b := widgets.Action(c, "选择 "+e.ID, func() {
					menu.Selected = e.ID
					if selectRow != nil {
						selectRow(e.ID)
					}
				}).FillWidth().Height(height).PaddingX(9).Gap(6)
				if active {
					b.Background(widgets.Shade)
				}
				if menu.Mark != nil {
					b.Gap(9).PaddingX(8)
				}
				b.Children(func() {
					if active {
						widgets.SelectionMark(c, height)
					}
					if menu.Mark != nil {
						widgets.Brand(c, e.ID, menu.Mark(e.ID), 25)
					} else if menu.CategoryIcons {
						widgets.Icon(c, e.ID, 15, widgets.Body)
						label := widgets.Flex(ui.Text(c, i18n.T(e.Name))).FontSize(13).TextColor(widgets.Ink).FontWeight(600).LineHeight(1.25).MaxLines(2)
						widgets.Tip(c, label, e.Name)
						widgets.Tip(c, widgets.Label(c, e.Note, 12, widgets.Body).MaxWidth(45), e.Note)
						return
					}
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						if menu.Mark != nil {
							name := ui.Text(c, e.Name).FillWidth().FontSize(14).TextColor(widgets.Ink).FontWeight(650).LineHeight(1.25).MaxLines(2)
							widgets.RawTip(c, name, e.Name)
						} else {
							widgets.RawTip(c, widgets.RawLabel(c, e.Name, 14, widgets.Ink).FontWeight(650), e.Name)
						}
						if menu.Mark != nil || e.Note != "" {
							widgets.Tip(c, widgets.Label(c, e.Note, 12, widgets.Body), e.Note)
						}
					})
				})
				if menu.Mark != nil {
					ui.Box(c).Height(4)
				} else if !menu.CategoryIcons {
					widgets.Rule(c)
				}
			})
			widgets.Label(c, fmt.Sprintf("%d 项", len(filtered)), 13, widgets.Body)
		})
		widgets.Flex(ui.Column(c.Key(chosen))).Children(func() {
			detail(chosen)
		})
	})
}

// DialogHost is implemented by the desktop so all pages share the same
// modal lifecycle, including cancellation of pending background reads.
type DialogHost interface {
	Prepare(title string, read func(context.Context) (*Sheet, error))
	PromptSheet(s *Sheet)
}

type Sheet struct {
	Title, Submit, Issue string
	Body                 func(*ui.Context)
	FullBody             func(*ui.Context)
	Progress             func(*ui.Context)
	Apply                func(context.Context) (string, error)
	SubmitLocal          func()
	Success              func(string)
	// Validate runs on the UI thread while editing and immediately before
	// submission. Return a short hint to block submission. Never perform I/O.
	Validate func() string
	// Saved overrides the default notice when Success is nil.
	Saved   string
	Working bool
	// Dirty reports unsaved user edits when leaving a form. Evaluated on
	// the UI thread only, never while Apply is running.
	Dirty     func() bool
	Dismiss   func()
	Opened    func()
	Transient bool
	// Next builds a confirmation or selection after a read-only Apply.
	// The opener stays on the stack with its draft and scroll position.
	Next func() *Sheet
	// Back keeps the opener alive until this step is cancelled or committed.
	Back bool
	// CommitsParent marks a review step that saves its immediate parent's draft.
	CommitsParent bool
	// Resume returns to a still-valid parent after a successful submission.
	Resume bool
	Scroll ui.ScrollState
	Width  float32
}

func (s *Sheet) Problem() string {
	if s.Working || s.Validate == nil {
		return ""
	}
	return s.Validate()
}

// When values include user data, localize the template before substituting them.
func Confirmation(title, explanation, verb string, apply func() error, values ...any) *Sheet {
	return &Sheet{Back: true, Title: title, Submit: verb, Body: func(c *ui.Context) {
		if len(values) > 0 {
			widgets.RawParagraph(c, i18n.F(explanation, values...))
			return
		}
		widgets.Paragraph(c, explanation)
	}, Apply: func(context.Context) (string, error) { return "", apply() }}
}

// ErrPickerCanceled returns the user to the same sheet and its draft after
// a nested native file or directory dialog closes without a selection.
var ErrPickerCanceled = errors.New("已取消选择")

var ErrChanged = errors.New("配置已在其他窗口更新，请刷新后重试")
