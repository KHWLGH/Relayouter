package history

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type readerSearch struct {
	open, focus bool
	text        string
	seek        core.Dataset[messageHit]
}

type messageHit struct {
	page *Transcript
	part int
}

// A tool result can be many screens tall. Place the matched words at
// the top of the row even when they fall beyond the original display cut.
func messageExcerpt(text, search string) sessions.Hit {
	terms := bodyTerms(search)
	if len(terms) == 0 || utf8.RuneCountInString(text) < 120 {
		return sessions.Hit{}
	}
	line := strings.Join(strings.Fields(text), " ")
	folded := strings.ToLower(line)
	offset := strings.Index(folded, terms[0])
	if offset < 0 && strings.Contains(line, "%") {
		line = unescapeSession(line)
		folded = strings.ToLower(line)
		offset = strings.Index(folded, terms[0])
	}
	if offset < 0 {
		return sessions.Hit{}
	}
	first := utf8.RuneCountInString(folded[:offset])
	runes := []rune(line)
	last := min(len(runes), first+utf8.RuneCountInString(terms[0]))
	return sessions.Hit{Before: string(runes[max(0, first-15):first]), Match: string(runes[first:last]), After: string(runes[last:min(len(runes), last+60)])}
}

func (d *Browser) OpenReaderSearch() {
	if d.Reader.Data == nil {
		return
	}
	core.DiscardData(&d.findMessage.seek)
	d.findMessage.open, d.findMessage.focus = true, true
	d.FocusBookSearch = false
}

func (d *Browser) CloseReaderSearch() bool {
	f := &d.findMessage
	active := f.open || f.seek.Busy
	core.DiscardData(&f.seek)
	*f = readerSearch{}
	return active
}

func (d *Browser) readerSearchBar(c *ui.Context, r *transcriptList) {
	f := &d.findMessage
	widgets.Row(c, 38).Gap(3).Children(func() {
		field := widgets.Flex(widgets.SearchField(c, "当前会话查找", &f.text, "查找当前会话")).Label(i18n.T("当前会话查找"))
		field.OnChange(func() {
			core.DiscardData(&f.seek)
			r.index(r.Entry, d.Options.SaidOnly, strings.TrimSpace(f.text))
		}).OnSubmit(func() { d.StepMessage(1) })
		field.OnShortcut(ui.Shift, ui.KeyEnter, func() { d.StepMessage(-1) })
		if f.focus {
			field.Focus()
			f.focus = false
		}
		d.matchControls(c, r)
		widgets.Tip(c, widgets.IconAction(c, "close", "关闭会话内查找", func() { d.CloseReaderSearch() }), "关闭会话内查找   Esc")
	})
}

func (d *Browser) matchControls(c *ui.Context, r *transcriptList) {
	if r.search == "" {
		return
	}
	if d.findMessage.seek.Busy {
		widgets.Action(c, "停止查找", func() { core.DiscardData(&d.findMessage.seek) }).Height(30).PaddingX(4).Children(func() {
			widgets.Label(c, "停止查找", 13, widgets.Ink)
		})
		return
	}
	n := len(r.Matches)
	if n == 0 && !r.partial {
		widgets.Label(c, "无匹配", 13, widgets.Body)
		return
	}
	step := func(delta int, name, icon, key string) {
		widgets.Tip(c, widgets.Action(c, name, func() { d.StepMessage(delta) }).Size(26, 30).KeepFocus(), name+"   "+key).Children(func() {
			widgets.Icon(c, icon, 14, widgets.Body)
		})
	}
	if n > 1 || r.partial {
		step(-1, "上一处命中", "prev", "Shift + F3")
	}
	if n > 0 {
		label := fmt.Sprintf("%d / %d 条", sort.SearchInts(r.Matches, r.Match)+1, n)
		tip := "定位当前匹配消息"
		if r.partial {
			label = fmt.Sprintf("%d / %d+", sort.SearchInts(r.Matches, r.Match)+1, n)
			tip = "当前片段的匹配数，翻到边界后继续查找整段会话"
		}
		widgets.Tip(c, widgets.Action(c, "定位命中消息", func() { r.StepMatch(0) }).Height(30).PaddingX(4).KeepFocus(), tip).Children(func() {
			widgets.Label(c, label, 13, widgets.Ink)
		})
	} else {
		widgets.Action(c, "查找整段会话", func() { d.StepMessage(1) }).Height(30).KeepFocus().Children(func() {
			widgets.Label(c, "继续查找", 13, widgets.Ink)
		})
	}
	if n > 1 || r.partial {
		step(1, "下一处命中", "next", "F3")
	}
}

// Step locally while possible. At a page boundary ask Magpie for the
// next matching segment, keeping the current page readable during I/O.
func (d *Browser) StepMessage(delta int) {
	r := &d.ReaderList
	if r.Entry == nil || r.search == "" || (delta != 1 && delta != -1) || d.findMessage.seek.Busy {
		return
	}
	next := sort.SearchInts(r.Matches, r.Match) + delta
	loaded := next >= 0 && next < len(r.Matches)
	if loaded && r.partial && r.Entry.Source != "gateway" && d.SessionSub == "" {
		loaded = !clippedBetween(r.Entry.Parts, r.Match, r.Matches[next])
	}
	if !r.partial || loaded {
		r.StepMatch(delta)
		return
	}
	if d.Reader.Busy || d.Books.Data == nil {
		return
	}
	s, ok := d.Books.Data.ByID[r.Entry.ID]
	if !ok {
		return
	}
	doc, sub, phrase := r.Entry, d.SessionSub, r.search
	anchor := -1
	if r.Match >= 0 {
		anchor = doc.From + r.Match
	}
	core.LoadData(d.Runtime, &d.findMessage.seek, true, func(ctx context.Context) (*messageHit, error) {
		return seekMessage(ctx, s, sub, doc, phrase, anchor, delta)
	})
}

func clippedBetween(parts []sessions.Part, first, last int) bool {
	from, to := min(first, last), max(first, last)
	return slices.ContainsFunc(parts[from+1:to], func(p sessions.Part) bool { return p.Cut != 0 })
}

func turnsIn(parts []sessions.Part) int {
	n := 0
	for _, p := range parts {
		if p.Role == "user" && (p.Kind == "" || p.Kind == "text") {
			n++
		}
	}
	return n
}

// A long transcript can start at a search hit and have unread messages on
// either side. Use absolute part offsets, not visible rows (which omit
// tools). Keep at most a candidate page and a wraparound page.
func seekMessage(ctx context.Context, s sessions.Session, sub string, doc *Transcript, phrase string, anchor, delta int) (*messageHit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	local := doc.Source != "gateway" && sub == ""
	if local {
		resolved, ok := sessions.Find(s.Agent, s.ID)
		if !ok || s.Path != "" && s.Path != resolved.Path {
			return nil, errors.New("会话来源已变动，请重新打开")
		}
		s = resolved
	}
	var before, from int
	// Start a forward search immediately after this message, even if
	// the first catalog hit was hundreds of chunks into the file.
	if delta > 0 && anchor >= doc.From && anchor < doc.From+len(doc.Parts) {
		from = anchor + 1
		before = doc.TurnsBefore + turnsIn(doc.Parts[:from-doc.From])
	}
	wrapForward := from > 0
	var best, wrap *messageHit
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var page *Transcript
		var err error
		if local {
			// Search the full text even when a display part was shortened.
			tr, readErr := sessions.ReadTranscript(s, sessions.ReadAsk{From: from, Whole: true})
			page, err = &Transcript{Transcript: tr, ID: doc.ID, LastFrom: from}, readErr
		} else {
			page, err = ReadSessionTranscript(ctx, doc.ID, s, from, "", sub)
		}
		if err != nil {
			return nil, err
		}
		if page.From != from || page.Source != doc.Source {
			return nil, errors.New("会话已变动，请刷新后查找")
		}
		page.TypedOnly, page.find, page.hit = doc.TypedOnly, doc.find, doc.hit
		page.TurnsBefore, page.Turns = before, doc.Turns
		found, _ := page.SearchMessages(phrase)
		for _, part := range found {
			hit := &messageHit{page: page, part: part}
			if delta > 0 {
				return hit, nil
			}
			if from+part < anchor || anchor < 0 {
				best = hit
			}
			wrap = hit
		}
		next := page.Next()
		if next == 0 && wrapForward {
			from, before, wrapForward = 0, 0, false
			continue
		}
		if next == 0 || delta < 0 && best != nil && anchor >= 0 && next >= anchor {
			break
		}
		if next <= from {
			return nil, errors.New("会话读取位置无效，请刷新后重试")
		}
		before += turnsIn(page.Parts)
		from = next
	}
	if best != nil {
		return best, nil
	}
	if wrap != nil {
		return wrap, nil
	}
	return nil, errors.New("整段会话中未找到匹配消息")
}

func (d *Browser) prepareReader(t *Transcript) *Transcript {
	r := &d.ReaderList
	f := &d.findMessage
	search := ""
	if f.open {
		search = strings.TrimSpace(f.text)
	} else if d.LocatedID == t.ID {
		search = t.find
	}
	if f.seek.Issue != "" {
		d.Tell(f.seek.Issue)
		core.DiscardData(&f.seek)
	}
	hit := f.seek.Data
	if hit != nil {
		core.DiscardData(&f.seek)
		t = hit.page
		d.Reader.Data = t
	}
	if f.open && t.TypedOnly != d.Options.TypedOnly {
		current := *t
		current.TypedOnly = d.Options.TypedOnly
		d.Reader.Data, t = &current, &current
	}
	first := r.Entry == nil
	r.sub = d.SessionSub
	var anchor int
	if first {
		anchor = d.restoreReader(t)
	}
	r.index(t, d.Options.SaidOnly, search)
	if anchor > 0 && search == "" {
		r.List.ScrollTo(r.rowOf(anchor), ui.Start)
	}
	if hit != nil && slices.Contains(r.Matches, hit.part) {
		r.selectMatch(hit.part)
	}
	return t
}
