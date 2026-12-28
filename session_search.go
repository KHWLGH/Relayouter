package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var sessionEscapes = regexp.MustCompile(`(%[\da-fA-F]{2})+`)
var commandTags = regexp.MustCompile(`</?[A-Za-z][\w-]*[^<>]*>`)

// Mirror sessions.typedPart for navigation within an already fetched
// transcript. The gateway provides the same prompt cleanup as the index.
func typedWords(p sessions.Part) string {
	if p.Role != "user" {
		return ""
	}
	text := strings.TrimSpace(p.Text)
	if p.Kind != "text" && p.Kind != "" && !(p.Kind == "context" && strings.HasPrefix(text, "<command-")) {
		return ""
	}
	if sessions.UserWords != nil {
		text = sessions.UserWords(text)
	}
	for _, lead := range []string{"This session is being continued from a previous conversation", "<local-command-caveat>", "<local-command-stdout>", "<local-command-stderr>"} {
		if strings.HasPrefix(text, lead) {
			return ""
		}
	}
	if strings.HasPrefix(text, "<command-") {
		text = strings.TrimSpace(commandTags.ReplaceAllString(text, " "))
	}
	return text
}

// A body search can match words far apart, or text in an escaped URL.
// Magpie may return only the first word in Hit.Match in that case.
func bodyTerms(phrase string) []string {
	pieces := strings.Split(sessions.NeedleOf(phrase), `"`)
	var terms []string
	for i, piece := range pieces {
		if i%2 != 0 && i < len(pieces)-1 {
			if term := strings.TrimSpace(piece); term != "" {
				terms = append(terms, term)
			}
		} else {
			terms = append(terms, strings.Fields(piece)...)
		}
	}
	return terms
}

func holdsTerms(text string, terms []string) bool {
	if text == "" || len(terms) == 0 {
		return false
	}
	holds := func(value string) bool {
		normalized := sessions.NeedleOf(value)
		for _, term := range terms {
			if !strings.Contains(normalized, term) {
				return false
			}
		}
		return true
	}
	if holds(text) {
		return true
	}
	if !strings.Contains(text, "%") {
		return false
	}
	plain := sessionEscapes.ReplaceAllStringFunc(text, func(run string) string {
		value, err := url.PathUnescape(run)
		if err != nil || !utf8.ValidString(value) {
			return run
		}
		return value
	})
	return plain != text && holds(plain)
}

type bookNavigation struct {
	sessionAgent, sessionFolder, sessionLabel string
	phrase                                    string
	locatedID                                 string
	searchDue                                 time.Time
	bookHits, otherHits                       dataset[sessionHits]
	sessionRates                              sessionSpeeds
	bookSelection                             map[string]bool
	selectionAnchor                           string
	closedProjects                            map[string]bool
}

type sessionHits struct {
	phrase   string
	matches  map[string]sessions.Hit
	ordered  []string
	status   string
	indexing bool
	retry    time.Time
}

func (d *desktop) bookHit(id string) (sessions.Hit, bool) {
	if hit, ok := d.bookHits.data.lookup(id); ok {
		return hit, true
	}
	return d.otherHits.data.lookup(id)
}

func (h *sessionHits) lookup(id string) (sessions.Hit, bool) {
	if h == nil {
		return sessions.Hit{}, false
	}
	match, ok := h.matches[strings.TrimPrefix(id, "gateway-")]
	return match, ok
}

// The same endpoint as Magpie searches the local index and gateway-only
// sessions, including turns where an agent added context to a user message.
func findSessions(ctx context.Context, phrase, agent string, typed bool) (*sessionHits, error) {
	q := url.Values{"agent": {fallback(agent, sessions.EveryAgent)}, "q": {phrase}}
	if typed {
		q.Set("only", "typed")
	}
	var result struct {
		Hits []struct {
			Agent, ID string
			sessions.Hit
		}
		Searched, Total, Indexed, Listed int
		Listing, Unread, Cut             bool
	}
	if err := management.Call(ctx, "sessions/search", q, nil, &result); err != nil {
		return nil, err
	}
	h := &sessionHits{phrase: phrase, matches: make(map[string]sessions.Hit, len(result.Hits))}
	for _, m := range result.Hits {
		h.matches[stats.SessionID(fallback(m.Agent, agent), m.ID)] = m.Hit
	}
	h.indexing = result.Listing || result.Indexed < result.Listed
	switch {
	case result.Listing:
		h.status = "正在整理会话索引…"
	case h.indexing:
		h.status = fmt.Sprintf("已索引 %d / %d", result.Indexed, result.Listed)
	case result.Cut:
		h.status = fmt.Sprintf("已查找 %d / %d", result.Searched, result.Total)
	case result.Unread:
		h.status = "仅能查找网关记录"
	default:
		h.status = fmt.Sprintf("正文匹配 %d 个会话", len(h.matches))
	}
	if h.indexing {
		h.retry = time.Now().Add(3 * time.Second)
	}
	return h, nil
}

// A second query reserves its own result limit for the other agents. It
// uses the local text index, so it can finish before a large agent scan.
func findOtherSessions(ctx context.Context, phrase, agent string, typed bool) (*sessionHits, error) {
	if off := sessions.OwnOff.Load(); off != nil && (*off)() {
		return &sessionHits{phrase: phrase}, nil
	}
	q := url.Values{"not": {agent}, "q": {phrase}, "limit": {"20"}}
	if typed {
		q.Set("only", "typed")
	}
	var result struct {
		Hits []struct {
			Agent, ID string
			Hit       sessions.Hit
		}
		Indexed, Total int
		Listing, Cut   bool
	}
	if err := management.Call(ctx, "sessions/said", q, nil, &result); err != nil {
		return nil, err
	}
	h := &sessionHits{phrase: phrase, matches: make(map[string]sessions.Hit, len(result.Hits))}
	for _, row := range result.Hits {
		id := stats.SessionID(row.Agent, row.ID)
		if _, ok := h.matches[id]; ok || id == "" || row.Agent == agent {
			continue
		}
		h.matches[id] = row.Hit
		h.ordered = append(h.ordered, id)
	}
	h.indexing = result.Listing || result.Indexed < result.Total
	if h.indexing {
		h.retry = time.Now().Add(3 * time.Second)
		h.status = fmt.Sprintf("已索引 %d / %d", result.Indexed, result.Total)
	} else if result.Cut {
		h.status = "显示最近匹配的会话"
	}
	return h, nil
}

func (d *desktop) resetBookNavigation() {
	discardData(&d.bookHits)
	discardData(&d.otherHits)
	d.bookNavigation = bookNavigation{}
	d.sessionMenu = collection{}
	if book := d.books.data; book != nil {
		book.filter = conversationFilter{}
		book.grouped, book.catalog, book.filtered, book.suggested = nil, nil, nil, nil
	}
}

func (d *desktop) searchBook() {
	d.searchDue = time.Time{}
	phrase := sessions.NeedleOf(d.phrase)
	if utf8.RuneCountInString(phrase) < 2 {
		discardData(&d.bookHits)
		discardData(&d.otherHits)
		return
	}
	d.searchBody(phrase, false)
	if d.sessionAgent != "" {
		d.searchBody(phrase, true)
	} else {
		discardData(&d.otherHits)
	}
}

func (d *desktop) searchBody(phrase string, other bool) {
	agent, typed := d.sessionAgent, d.options.TypedOnly
	target, search := &d.bookHits, findSessions
	if other {
		target, search = &d.otherHits, findOtherSessions
	}
	loadData(d, target, true, func(ctx context.Context) (*sessionHits, error) {
		return search(ctx, phrase, agent, typed)
	})
}

func (d *desktop) editBookSearch() {
	discardData(&d.bookHits)
	discardData(&d.otherHits)
	if book := d.books.data; book != nil {
		book.catalog, book.suggested = nil, nil
	}
	d.locatedID = ""
	d.searchDue = time.Time{}
	d.sessionMenu.lists.ScrollTo(0, ui.Start)
	d.sessionMenu.revealed = ""
	if utf8.RuneCountInString(sessions.NeedleOf(d.phrase)) >= 2 {
		d.searchDue = time.Now().Add(300 * time.Millisecond)
	}
}

func (d *desktop) updateBookSearch(c *ui.Context) {
	if !d.searchDue.IsZero() {
		if wait := time.Until(d.searchDue); wait > 0 {
			c.After(wait)
		} else {
			d.searchBook()
		}
		return
	}
	for _, target := range []*dataset[sessionHits]{&d.bookHits, &d.otherHits} {
		h := target.data
		if h == nil || h.retry.IsZero() || target.busy || target.issue != "" {
			continue
		}
		if wait := time.Until(h.retry); wait > 0 {
			c.After(wait)
		} else {
			d.searchBody(h.phrase, target == &d.otherHits)
		}
	}
}

func (d *desktop) bookFilters(c *ui.Context, book *conversations) {
	d.updateBookSearch(c)
	row(c, 35).Gap(2).Children(func() {
		field := flex(searchField(c, "会话全文查找", &d.phrase, "搜索标题或正文")).Label("会话全文查找")
		field.Tooltip("查找标题、目录、模型、标签或正文   Ctrl + F").OnSubmit(d.searchBook).OnChange(d.editBookSearch)
		field.OnShortcut(0, ui.KeyDown, func() { d.stepBook(book, 1) })
		field.OnShortcut(0, ui.KeyUp, func() { d.stepBook(book, -1) })
		if d.focusBookSearch {
			field.Focus()
			d.focusBookSearch = false
		}
		if d.phrase != "" {
			action(c, "清空搜索", func() {
				d.phrase = ""
				d.editBookSearch()
				d.focusBookSearch = true
			}).Size(23, 32).Tooltip("清空搜索   Esc").Children(func() {
				ui.Icon(c, closeIcon).Size(14, 14).TextColor(body)
			})
		}
	})
	if d.phrase != "" || d.options.TypedOnly {
		ui.Checkbox(c.Key("仅我的输入"), &d.options.TypedOnly, "仅搜索我输入的正文").OnChange(func() {
			d.savePreferences()
			d.editBookSearch()
			d.searchBook()
		})
	}
	row(c, 35).Gap(4).Children(func() {
		d.picker.field(c, "Agent", d.sessionAgent, contextAgentName(fallback(d.sessionAgent, "Agent")), false, func() []item {
			opts := make([]item, 0, len(book.agents))
			for _, agent := range book.agents {
				opts = append(opts, item{agent, contextAgentName(agent), ""})
			}
			return opts
		}, func(id string) {
			d.sessionAgent = id
			d.sessionMenu = collection{}
			d.editBookSearch()
			d.searchBook()
		})
		title := "项目"
		if d.sessionFolder != "" {
			title = placeName(d.sessionFolder)
		}
		d.picker.field(c, "项目", d.sessionFolder, title, false, func() []item {
			opts := make([]item, 0, len(book.folders))
			for _, dir := range book.folders {
				opts = append(opts, item{dir, placeName(dir), dir})
			}
			return opts
		}, func(id string) {
			d.sessionFolder = id
			d.sessionMenu = collection{}
		})
	})
	if d.sessionLabel != "" {
		action(c, "清除会话标签", func() {
			d.sessionLabel = ""
			d.sessionMenu = collection{}
		}).FillWidth().Height(28).Gap(6).PaddingX(7).Background(soft).Children(func() {
			icon(c, "tag", 14, body)
			flex(label(c, d.sessionLabel, 13, ink))
			ui.Icon(c, closeIcon).Size(13, 13).TextColor(body)
		})
	}
	switch {
	case d.bookHits.busy && d.bookHits.data == nil:
		label(c, "正在查找正文…", 13, body)
	case d.bookHits.issue != "":
		action(c, "重新查找正文", d.searchBook).Height(24).Tooltip(d.bookHits.issue).Children(func() { label(c, "查找失败，点此重试", 13, ink) })
	case d.otherHits.issue != "":
		action(c, "重查其他 Agent", d.searchBook).Height(24).Tooltip(d.otherHits.issue).Children(func() { label(c, "其他 Agent 查找失败，重试", 13, ink) })
	case d.bookHits.data != nil && (d.bookHits.data.indexing || d.otherHits.data == nil):
		label(c, d.bookHits.data.status, 13, body)
	case d.otherHits.data != nil && d.otherHits.data.indexing:
		label(c, d.otherHits.data.status, 13, body)
	}
}
