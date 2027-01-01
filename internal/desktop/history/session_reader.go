package history

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A transcript chunk can contain thousands of short tool calls. Retain
// offsets into the source so hiding tools keeps the same message in view.
type transcriptList struct {
	Entry                      *Transcript
	sub                        string
	groups                     []turnSteps
	toggled                    map[turnKey]bool
	matchFolded                bool
	search                     string
	saidOnly, details, partial bool
	Rows, Turns                []int
	List                       ui.ListState
	expanded                   map[int]bool
	Match                      int
	Matches                    []int
	excerpt                    sessions.Hit
}

// Append one Magpie chunk or replace just the last one during a live
// refresh. Earlier turns, offsets and reader position remain available.
func JoinTranscript(previous, tail *Transcript) (*Transcript, error) {
	n := tail.From - previous.From
	if tail.ID != previous.ID || tail.Source != previous.Source || n < 0 || n > len(previous.Parts) {
		return nil, errors.New("会话来源或消息位置已变动，请重新打开")
	}
	next := *previous
	next.Parts = slices.Concat(previous.Parts[:n], tail.Parts)
	next.LastFrom = tail.From
	next.Cut, next.Tail, next.Captured = tail.Cut, tail.Tail, tail.Captured
	if n == 0 && tail.Turns > 0 {
		next.Turns, next.TurnsBefore = tail.Turns, tail.TurnsBefore
	}
	if len(tail.Parts) == 0 {
		next.Tail = false
		next.Cut = tail.Source == "gateway" && tail.Cut
	}
	return &next, nil
}

func (d *Browser) loadTranscriptTail(s sessions.Session, previous *Transcript, from int) {
	core.DiscardData(&d.findMessage.seek)
	sub := d.SessionSub
	core.LoadData(d.Runtime, &d.Reader, true, func(ctx context.Context) (*Transcript, error) {
		tail, err := ReadSessionTranscript(ctx, previous.ID, s, from, "", sub)
		if err != nil {
			return nil, err
		}
		if tail.From != from {
			return nil, errors.New("会话位置已变动，请重新打开")
		}
		return JoinTranscript(previous, tail)
	})
}

func spokenPart(p sessions.Part) bool {
	return (p.Role == "user" || p.Role == "assistant") && (p.Kind == "" || p.Kind == "text" || p.Kind == "image")
}

// The catalog returns one example per session. Navigate among all the
// matching messages already loaded, starting at the example's role and kind.
func (t *Transcript) SearchMessages(search string) ([]int, int) {
	if search == "" {
		return nil, -1
	}
	terms := bodyTerms(search)
	var found []int
	match, near := -1, -1
	for i, p := range t.Parts {
		if p.Kind == "image" || p.Text == "" {
			continue
		}
		text := p.Text
		if t.TypedOnly {
			text = typedWords(p)
		}
		if !holdsTerms(text, terms) {
			continue
		}
		found = append(found, i)
		if search != t.find || t.hit.Role != "" && p.Role != t.hit.Role {
			continue
		}
		if match < 0 && (t.hit.Kind == p.Kind || t.hit.Kind == "" && spokenPart(p)) {
			match = i
		}
		if near < 0 {
			near = i
		}
	}
	if match < 0 {
		match = near
	}
	if match < 0 && len(found) > 0 {
		match = found[0]
	}
	return found, match
}

func (r *transcriptList) index(t *Transcript, saidOnly bool, search string) {
	if r.Entry == t && r.saidOnly == saidOnly && r.search == search {
		return
	}
	anchor := 0
	sameChunk := r.Entry != nil && r.Entry.ID == t.ID && r.Entry.From == t.From
	if !sameChunk {
		r.expanded = nil
		if r.Entry != nil && r.Entry.ID != t.ID {
			r.toggled = nil
		}
	}
	if !sameChunk || r.search != search || r.saidOnly != saidOnly {
		r.matchFolded = false
	}
	retainScroll := sameChunk && r.saidOnly == saidOnly
	if sameChunk && (search == r.search || search == "") {
		if search == "" {
			r.Match, r.Matches = -1, nil
		} else if r.Entry != t {
			var first int
			r.Matches, first = t.SearchMessages(search)
			if !slices.Contains(r.Matches, r.Match) {
				r.Match = first
			}
		}
		if first, _ := r.List.Visible(); first >= 0 && first < len(r.Rows) {
			anchor = r.Rows[first]
		}
	} else {
		retainScroll = false
		r.Matches, r.Match = t.SearchMessages(search)
		if r.Match >= 0 {
			anchor = r.Match
		}
	}
	if r.Entry != t {
		r.groups = groupSteps(t.Parts)
	}
	r.Entry, r.saidOnly, r.search = t, saidOnly, search
	r.partial = t.From > 0 || t.Next() > 0 || t.Source != "gateway" && slices.ContainsFunc(t.Parts, func(p sessions.Part) bool { return p.Cut > 0 })
	if !retainScroll {
		r.List = ui.ListState{}
	}
	r.rebuildRows()
	r.updateExcerpt()
	if anchor > 0 && len(r.Rows) > 0 {
		row := r.rowOf(anchor)
		if !retainScroll || r.Rows[row] != anchor {
			r.List.ScrollTo(row, ui.Start)
		}
	}
}

func (r *transcriptList) rebuildRows() {
	r.Rows, r.Turns = r.Rows[:0], r.Turns[:0]
	r.details = len(r.groups) != 0
	if r.Match >= 0 && !spokenPart(r.Entry.Parts[r.Match]) {
		r.expandMatch()
	}
	group := 0
	for i := 0; i < len(r.Entry.Parts); i++ {
		if group < len(r.groups) && i == r.groups[group].first {
			g := &r.groups[group]
			group++
			g.open = r.groupOpen(g)
			if !g.open {
				r.Rows = append(r.Rows, g.header())
				i = g.end - 1
				continue
			}
		}
		p := r.Entry.Parts[i]
		if p.Role == "user" && (p.Kind == "text" || p.Kind == "") {
			r.Turns = append(r.Turns, len(r.Rows))
		}
		r.Rows = append(r.Rows, i)
	}
}

func (r *transcriptList) expandMatch() {
	if r.expanded == nil {
		r.expanded = make(map[int]bool)
	}
	r.expanded[r.Match] = true
}

func (r *transcriptList) StepMatch(delta int) {
	n := len(r.Matches)
	if n == 0 {
		return
	}
	i := sort.SearchInts(r.Matches, r.Match)
	r.selectMatch(r.Matches[(i+delta+n)%n])
}

func (r *transcriptList) selectMatch(match int) {
	old := r.stepsAt(r.Match)
	r.Match = match
	r.matchFolded = false
	r.updateExcerpt()
	current := r.stepsAt(match)
	if old != nil && old.open != r.groupOpen(old) || current != nil && current.open != r.groupOpen(current) {
		r.rebuildRows()
	} else if !spokenPart(r.Entry.Parts[match]) {
		r.expandMatch()
	}
	r.List.ScrollTo(r.rowOf(r.Match), ui.Start)
}

func (r *transcriptList) updateExcerpt() {
	r.excerpt = sessions.Hit{}
	if r.Match >= 0 {
		r.excerpt = messageExcerpt(r.Entry.Parts[r.Match].Text, r.search)
	}
}

// Magpie's turns are the text messages the user wrote. When a search starts
// in the middle of the file its offset is already in TurnsBefore.
func (d *Browser) turnPicker(c *ui.Context, r *transcriptList) {
	first, _ := r.List.Visible()
	current := max(0, sort.SearchInts(r.Turns, first+1)-1)
	start := r.Entry.TurnsBefore
	total := max(r.Entry.Turns, start+len(r.Turns))
	move := func(i int) {
		if i >= 0 && i < len(r.Turns) {
			r.List.ScrollTo(r.Turns[i], ui.Start)
		}
	}
	step := func(dir int, key, title string) {
		next := current + dir
		widgets.Tip(c, widgets.Action(c, title, func() { move(next) }).Size(28, 30).Disabled(next < 0 || next >= len(r.Turns)), title).Children(func() {
			widgets.Icon(c, key, 15, widgets.Body)
		})
	}
	step(-1, "prev", "上一轮")
	const key = "会话轮次"
	anchor := widgets.Tip(c, widgets.Action(c, key, func() {
		p := &d.Picker
		if p.Open && p.Key == key {
			p.Open = false
			return
		}
		items := make([]widgets.Item, 0, len(r.Turns))
		for i, row := range r.Turns {
			prompt := r.Entry.Parts[r.Rows[row]].Text
			n := strconv.Itoa(start + i + 1)
			items = append(items, widgets.Item{ID: n, Name: n + "  " + strings.Join(strings.Fields(prompt), " "), Note: ""})
		}
		*p = widgets.UsagePicker{Key: key, Open: true, Focus: true, Cursor: current, Options: items, Visible: slices.Clone(items)}
		p.List.ScrollIntoView(current)
	}).Height(30).Gap(5).PaddingX(5), "跳转到这一轮对话")
	anchor.Children(func() {
		widgets.Label(c, i18n.F("%d / %d 轮", start+current+1, total), 13, widgets.Ink)
		ui.Icon(c, widgets.DownIcon).Size(12, 12).TextColor(widgets.Body)
	})
	if p := &d.Picker; p.Key == key && p.Open {
		p.Popup(c, anchor, "轮次", "", false, true, func(id string) {
			n, err := strconv.Atoi(id)
			if err == nil {
				move(n - start - 1)
			}
		})
	}
	step(1, "next", "下一轮")
}

func (d *Browser) parts(c *ui.Context, s sessions.Session, t *Transcript) {
	r := &d.ReaderList
	t = d.prepareReader(t)
	if d.findMessage.open {
		d.readerSearchBar(c, r)
	}
	showMatches := !d.findMessage.open && r.search != ""
	if len(r.Turns) > 1 || r.details || showMatches {
		wrapMatches := r.details && len(r.Turns) > 1 && showMatches && d.ContentWidth < 750
		widgets.Row(c, 42).Gap(3).Children(func() {
			if len(r.Turns) > 1 {
				d.turnPicker(c, r)
			}
			ui.Spacer(c)
			if showMatches && !wrapMatches {
				d.matchControls(c, r)
				ui.Spacer(c)
			}
			if r.details {
				for _, v := range []struct {
					label string
					said  bool
				}{{"完整", false}, {"仅对话", true}} {
					widgets.Segment(c, "阅读"+v.label, v.label, d.Options.SaidOnly == v.said, func() {
						d.Options.SaidOnly = v.said
						d.Host.SavePreferences()
					})
				}
			}
		})
		if wrapMatches {
			widgets.Row(c, 34).Gap(5).Children(func() {
				widgets.Flex(widgets.Label(c, "搜索结果", 13, widgets.Body))
				d.matchControls(c, r)
			})
		}
	}
	if len(r.Rows) == 0 {
		widgets.ScrollPage(c, "空会话", func() {
			msg := "会话暂无可读消息"
			if len(t.Parts) > 0 {
				msg = "这段记录只有工具调用或上下文"
			}
			widgets.Empty(c, msg)
		})
	} else {
		key := fmt.Sprintf("parts/%s/%s/%d/%t", t.ID, d.SessionSub, t.From, r.saidOnly)
		r.List.Key = func(i int) any {
			idx := r.Rows[i]
			if g := r.stepsAt(idx); g != nil && !g.open {
				return g.first
			}
			return idx
		}
		widgets.List(c.Key(key), &r.List, len(r.Rows), func(i int) {
			idx := r.Rows[i]
			g := r.stepsAt(idx)
			if g != nil && g.header() == idx {
				r.stepBar(c, g)
				if !g.open && g.answer < 0 {
					return
				}
			}
			part := t.Parts[idx]
			if g != nil && idx != g.answer {
				ui.Column(c).FillWidth().PaddingLeft(18).Children(func() {
					ui.Box(c).Absolute().Left(7).Top(0).Bottom(0).Width(1).Background(widgets.Line).IgnoreInput(true)
					d.message(c, r, s, part, idx)
				})
				return
			}
			d.message(c, r, s, part, idx)
		})
	}
	next := t.Next()
	if next > t.From || t.From > 0 || t.Source == "gateway" && t.Cut {
		widgets.Row(c, 44).Gap(10).Children(func() {
			text := fmt.Sprintf("消息 %d – %d", t.From+1, t.From+len(t.Parts))
			if next == 0 && t.Source == "gateway" && t.Cut {
				text = "部分网关内容未完整记录"
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, text, 13, widgets.Body)), text)
			if t.From > 0 {
				widgets.Button(c, "从头阅读", false, func() {
					d.startReader(t.ID, s, "", sessions.Hit{})
					d.forgetPosition(sessionLocation{id: t.ID, sub: d.SessionSub})
				})
			}
			if next > t.From {
				title := "加载更多消息"
				if d.Reader.Busy {
					title = "正在读取…"
				}
				widgets.Button(c, title, false, func() {
					d.loadTranscriptTail(s, t, next)
				}).Disabled(d.Reader.Busy)
			}
		})
	}
}

func (d *Browser) message(c *ui.Context, r *transcriptList, s sessions.Session, p sessions.Part, idx int) {
	n := strconv.Itoa(r.Entry.From + idx + 1)
	who := widgets.Fallback(p.Name, widgets.Fallback(p.Role, p.Kind))
	if spokenPart(p) {
		if p.Role == "user" {
			who = widgets.Fallback(p.By, i18n.T("我"))
		} else {
			who = clientOf(&s).name()
		}
	} else {
		kind := map[string]string{"tool_use": "工具调用", "tool_result": "工具结果", "thinking": "思考", "context": "上下文"}
		who = strings.TrimSpace(widgets.Fallback(i18n.T(kind[p.Kind]), p.Kind) + "  " + p.Name)
	}
	open := spokenPart(p) || r.expanded[idx]
	widgets.Row(c, 43).Gap(10).Children(func() {
		if spokenPart(p) {
			if g := r.stepsAt(idx); g != nil && g.answer != idx {
				widgets.Label(c, "进度", 14, widgets.Body).FontWeight(600)
			} else {
				widgets.RawLabel(c, who, 15, widgets.Ink).FontWeight(670)
			}
			widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, p.Model, 13, widgets.Body)), p.Model)
		} else {
			widgets.Flex(widgets.TextAction(c, "展开消息 "+n, func() {
				if r.expanded == nil {
					r.expanded = make(map[int]bool)
				}
				r.expanded[idx] = !r.expanded[idx]
			})).Gap(8).Height(36).Children(func() {
				treeIcon(c, open)
				widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, who, 14, widgets.Body)), who)
			})
		}
		if idx == r.Match {
			widgets.Tip(c, widgets.Label(c, "搜索命中", 12, widgets.Ink).FontWeight(640), r.search)
		}
		widgets.Action(c, "复制消息 "+n, func() { d.CopyText(p.Text) }).Disabled(p.Text == "").Padding(6).Children(func() { widgets.Label(c, "复制", 13, widgets.Body) })
	})
	if open {
		if h := r.excerpt; idx == r.Match && h.Match != "" {
			ui.RichText(c, ui.Span{Text: h.Before}, ui.Span{Text: h.Match, Weight: 700, Underline: true}, ui.Span{Text: h.After}).Font(c.Theme().Font).FontSize(14).TextColor(widgets.Ink).FillWidth().Padding(7).Background(widgets.Shade)
		}
		if p.Role == "assistant" && spokenPart(p) && p.Text != "" {
			markdown.View(c.Key(idx), p.Text, &markdown.Options{Theme: &markdown.Theme{CodeFont: widgets.Tokens.Font.Mo}})
		} else {
			widgets.RawParagraph(c, widgets.Fallback(p.Text, p.Kind))
		}
		if p.Cut != 0 {
			widgets.Label(c, fmt.Sprintf("还有 %d 个字符未显示", p.Cut), 13, widgets.Body)
		}
		ui.Box(c).Height(12)
	}
	widgets.Rule(c)
}
