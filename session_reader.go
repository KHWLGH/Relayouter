package main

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
)

// A transcript chunk can contain thousands of short tool calls. Retain
// offsets into the source so hiding tools keeps the same message in view.
type transcriptList struct {
	entry             *transcript
	search            string
	saidOnly, details bool
	rows, turns       []int
	list              ui.ListState
	expanded          map[int]bool
	match             int
	matches           []int
}

// Append one Magpie chunk or replace just the last one during a live
// refresh. Earlier turns, offsets and reader position remain available.
func joinTranscript(previous, tail *transcript) (*transcript, error) {
	n := tail.From - previous.From
	if tail.id != previous.id || tail.Source != previous.Source || n < 0 || n > len(previous.Parts) {
		return nil, errors.New("会话来源或消息位置已变动，请重新打开")
	}
	next := *previous
	next.Parts = slices.Concat(previous.Parts[:n], tail.Parts)
	next.lastFrom = tail.From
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

func (d *desktop) loadTranscriptTail(s sessions.Session, previous *transcript, from int) {
	sub := d.sessionSub
	loadData(d, &d.reader, true, func(ctx context.Context) (*transcript, error) {
		tail, err := readSessionTranscript(ctx, previous.id, s, from, "", sub)
		if err != nil {
			return nil, err
		}
		if tail.From != from {
			return nil, errors.New("会话位置已变动，请重新打开")
		}
		return joinTranscript(previous, tail)
	})
}

func spokenPart(p sessions.Part) bool {
	return (p.Role == "user" || p.Role == "assistant") && (p.Kind == "" || p.Kind == "text" || p.Kind == "image")
}

// The catalog returns one example per session. Navigate among all the
// matching messages already loaded, starting at the example's role and kind.
func (t *transcript) searchMessages(search string) ([]int, int) {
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
		if t.typedOnly {
			text = typedWords(p)
		}
		if !holdsTerms(text, terms) {
			continue
		}
		found = append(found, i)
		if t.hit.Role != "" && p.Role != t.hit.Role {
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

func (r *transcriptList) index(t *transcript, saidOnly bool, search string) {
	if r.entry == t && r.saidOnly == saidOnly && r.search == search {
		return
	}
	anchor := 0
	sameChunk := r.entry != nil && r.entry.id == t.id && r.entry.From == t.From
	retainScroll := sameChunk && r.saidOnly == saidOnly
	if sameChunk && (search == r.search || search == "") {
		if search == "" {
			r.match, r.matches = -1, nil
		} else if r.entry != t {
			var first int
			r.matches, first = t.searchMessages(search)
			if !slices.Contains(r.matches, r.match) {
				r.match = first
			}
		}
		if first, _ := r.list.Visible(); first >= 0 && first < len(r.rows) {
			anchor = r.rows[first]
		}
	} else {
		retainScroll = false
		r.matches, r.match = t.searchMessages(search)
		if r.match >= 0 {
			anchor = r.match
		}
	}
	r.entry, r.saidOnly, r.search = t, saidOnly, search
	if !retainScroll {
		r.list = ui.ListState{}
	}
	r.rebuildRows()
	if !retainScroll && anchor > 0 && len(r.rows) > 0 {
		r.list.ScrollTo(min(len(r.rows)-1, sort.SearchInts(r.rows, anchor)), ui.Start)
	}
}

func (r *transcriptList) rebuildRows() {
	r.rows, r.turns = r.rows[:0], r.turns[:0]
	r.details = false
	for i, p := range r.entry.Parts {
		if !spokenPart(p) {
			r.details = true
			if i == r.match {
				r.expandMatch()
			} else if r.saidOnly {
				continue
			}
		}
		if p.Role == "user" && (p.Kind == "text" || p.Kind == "") {
			r.turns = append(r.turns, len(r.rows))
		}
		r.rows = append(r.rows, i)
	}
}

func (r *transcriptList) expandMatch() {
	if r.expanded == nil {
		r.expanded = make(map[int]bool)
	}
	r.expanded[r.match] = true
}

func (r *transcriptList) stepMatch(delta int) {
	n := len(r.matches)
	if n == 0 {
		return
	}
	previous := r.match
	i := sort.SearchInts(r.matches, previous)
	r.match = r.matches[(i+delta+n)%n]
	detail := !spokenPart(r.entry.Parts[r.match])
	if r.saidOnly && r.match != previous && (detail || !spokenPart(r.entry.Parts[previous])) {
		r.rebuildRows()
	} else if detail {
		r.expandMatch()
	}
	r.list.ScrollTo(sort.SearchInts(r.rows, r.match), ui.Start)
}

func (r *transcriptList) matchControls(c *ui.Context) {
	n := len(r.matches)
	if n == 0 {
		return
	}
	current := sort.SearchInts(r.matches, r.match)
	if n > 1 {
		action(c, "上一处命中", func() { r.stepMatch(-1) }).Size(26, 30).KeepFocus().Tooltip("上一条匹配消息   Shift + F3").Children(func() {
			icon(c, "prev", 14, body)
		})
	}
	action(c, "定位命中消息", func() { r.stepMatch(0) }).Height(30).PaddingX(4).KeepFocus().Tooltip("在已加载的消息中定位匹配项").Children(func() {
		label(c, fmt.Sprintf("%d / %d 条", current+1, n), 13, ink)
	})
	if n > 1 {
		action(c, "下一处命中", func() { r.stepMatch(1) }).Size(26, 30).KeepFocus().Tooltip("下一条匹配消息   F3").Children(func() {
			icon(c, "next", 14, body)
		})
	}
}

// Magpie's turns are the text messages the user wrote. When a search starts
// in the middle of the file its offset is already in TurnsBefore.
func (d *desktop) turnPicker(c *ui.Context, r *transcriptList) {
	first, _ := r.list.Visible()
	current := max(0, sort.SearchInts(r.turns, first+1)-1)
	start := r.entry.TurnsBefore
	total := max(r.entry.Turns, start+len(r.turns))
	move := func(i int) {
		if i >= 0 && i < len(r.turns) {
			r.list.ScrollTo(r.turns[i], ui.Start)
		}
	}
	step := func(dir int, key, title string) {
		next := current + dir
		action(c, title, func() { move(next) }).Size(28, 30).Disabled(next < 0 || next >= len(r.turns)).Tooltip(title).Children(func() {
			icon(c, key, 15, body)
		})
	}
	step(-1, "prev", "上一轮")
	const key = "会话轮次"
	anchor := action(c, key, func() {
		p := &d.picker
		if p.open && p.key == key {
			p.open = false
			return
		}
		items := make([]item, 0, len(r.turns))
		for i, row := range r.turns {
			prompt := r.entry.Parts[r.rows[row]].Text
			n := strconv.Itoa(start + i + 1)
			items = append(items, item{n, n + "  " + strings.Join(strings.Fields(prompt), " "), ""})
		}
		*p = usagePicker{key: key, open: true, focus: true, cursor: current, options: items, visible: slices.Clone(items)}
		p.list.ScrollIntoView(current)
	}).Height(30).Gap(5).PaddingX(5).Tooltip("跳转到这一轮对话")
	anchor.Children(func() {
		label(c, fmt.Sprintf("%d / %d 轮", start+current+1, total), 13, ink)
		ui.Icon(c, downIcon).Size(12, 12).TextColor(body)
	})
	if p := &d.picker; p.key == key && p.open {
		p.popup(c, anchor, "轮次", "", false, true, func(id string) {
			n, err := strconv.Atoi(id)
			if err == nil {
				move(n - start - 1)
			}
		})
	}
	step(1, "next", "下一轮")
}

func (d *desktop) parts(c *ui.Context, s sessions.Session, t *transcript) {
	r := &d.readerList
	search := ""
	if d.locatedID == t.id {
		search = t.find
	}
	r.index(t, d.options.SaidOnly, search)
	if len(r.turns) > 1 || r.details || len(r.matches) > 0 {
		wrapMatches := r.details && len(r.turns) > 1 && len(r.matches) > 0 && d.contentWidth < 710
		row(c, 42).Gap(3).Children(func() {
			if len(r.turns) > 1 {
				d.turnPicker(c, r)
			}
			ui.Spacer(c)
			if len(r.matches) > 0 && !wrapMatches {
				r.matchControls(c)
				ui.Spacer(c)
			}
			if r.details {
				for _, v := range []struct {
					label string
					said  bool
				}{{"完整", false}, {"仅对话", true}} {
					segment(c, "阅读"+v.label, v.label, d.options.SaidOnly == v.said, func() {
						d.options.SaidOnly = v.said
						d.savePreferences()
					})
				}
			}
		})
		if wrapMatches {
			row(c, 34).Gap(5).Children(func() {
				flex(label(c, "搜索结果", 13, body))
				r.matchControls(c)
			})
		}
	}
	if len(r.rows) == 0 {
		scrollPage(c, "空会话", func() {
			msg := "会话暂无可读消息"
			if len(t.Parts) > 0 {
				msg = "这段记录只有工具调用或上下文"
			}
			empty(c, msg)
		})
	} else {
		key := fmt.Sprintf("parts/%s/%s/%d/%t", t.id, d.sessionSub, t.From, r.saidOnly)
		ui.List(c.Key(key), &r.list, len(r.rows), func(i int) {
			idx := r.rows[i]
			part := t.Parts[idx]
			d.message(c, r, s, part, idx)
		}).FillWidth().Grow(1).Basis(0).MinHeight(0)
	}
	next := t.Next()
	if next > t.From || t.From > 0 || t.Source == "gateway" && t.Cut {
		row(c, 44).Gap(10).Children(func() {
			text := fmt.Sprintf("消息 %d – %d", t.From+1, t.From+len(t.Parts))
			if next == 0 && t.Source == "gateway" && t.Cut {
				text = "部分网关内容未完整记录"
			}
			flex(label(c, text, 13, body)).Tooltip(text)
			if t.From > 0 {
				button(c, "从头阅读", false, func() { d.startReader(t.id, s, "", sessions.Hit{}) })
			}
			if next > t.From {
				title := "加载更多消息"
				if d.reader.busy {
					title = "正在读取…"
				}
				button(c, title, false, func() {
					d.loadTranscriptTail(s, t, next)
				}).Disabled(d.reader.busy)
			}
		})
	}
}

func (d *desktop) message(c *ui.Context, r *transcriptList, s sessions.Session, p sessions.Part, idx int) {
	n := strconv.Itoa(r.entry.From + idx + 1)
	who := fallback(p.Name, fallback(p.Role, p.Kind))
	if spokenPart(p) {
		if p.Role == "user" {
			who = fallback(p.By, "我")
		} else {
			who = contextAgentName(s.Agent)
		}
	} else {
		kind := map[string]string{"tool_use": "工具调用", "tool_result": "工具结果", "thinking": "思考", "context": "上下文"}
		who = strings.TrimSpace(fallback(kind[p.Kind], p.Kind) + "  " + p.Name)
	}
	open := spokenPart(p) || r.expanded[idx]
	row(c, 43).Gap(10).Children(func() {
		if spokenPart(p) {
			label(c, who, 15, ink).FontWeight(670)
			flex(label(c, p.Model, 13, body)).Tooltip(p.Model)
		} else {
			flex(action(c, "展开消息 "+n, func() {
				if r.expanded == nil {
					r.expanded = make(map[int]bool)
				}
				r.expanded[idx] = !r.expanded[idx]
			})).Gap(8).Height(36).Children(func() {
				if open {
					ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
				} else {
					icon(c, "next", 14, body)
				}
				flex(label(c, who, 14, body)).Tooltip(who)
			})
		}
		if idx == r.match {
			label(c, "搜索命中", 12, ink).FontWeight(640).Tooltip(r.entry.find)
		}
		action(c, "复制消息 "+n, func() { d.copyText(p.Text) }).Disabled(p.Text == "").Padding(6).Children(func() { label(c, "复制", 13, body) })
	})
	if open {
		if p.Role == "assistant" && spokenPart(p) && p.Text != "" {
			markdown.View(c.Key(idx), p.Text, nil)
		} else {
			paragraph(c, fallback(p.Text, p.Kind))
		}
		if p.Cut != 0 {
			label(c, fmt.Sprintf("还有 %d 个字符未显示", p.Cut), 13, body)
		}
		ui.Box(c).Height(12)
	}
	rule(c)
}
