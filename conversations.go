package main

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type conversations struct {
	items            []item
	byID             map[string]sessions.Session
	agents           []string
	folders          []string
	marked           labels.View
	tags             map[string][]string
	filter           conversationFilter
	filtered         []item
	grouped          []item
	catalog          []item
	withProjects     bool
	suggested        *sessionHits
	cursor           int
	selectionChecked bool
}
type conversationFilter struct {
	agent, folder, label, search string
	hits                         *sessionHits
}

func (book *conversations) matches(e item, s sessions.Session, search string) bool {
	if matches(search, e.name, e.note, s.Cwd, s.Title, s.Nickname, s.ID) || matches(search, book.tags[e.id]...) {
		return true
	}
	for _, model := range s.Conversation().Models {
		if matches(search, model.Model) {
			return true
		}
	}
	return false
}

// Cache the rows until the query, search results or catalog changes. Keeping
// the catalog intact lets the next keystroke immediately search all titles.
func (book *conversations) rows(filter conversationFilter) []item {
	if book.filter == filter {
		if filter == (conversationFilter{}) {
			return book.items
		}
		return book.filtered
	}
	book.filter = filter
	book.grouped, book.catalog = nil, nil
	book.selectionChecked = false
	if filter == (conversationFilter{}) {
		return book.items
	}
	book.filtered = book.filtered[:0]
	for _, e := range book.items {
		s := book.byID[e.id]
		if filter.agent != "" && fallback(s.App, s.Agent) != filter.agent || filter.folder != "" && s.Cwd != filter.folder {
			continue
		}
		if filter.label != "" && !slices.Contains(book.tags[e.id], filter.label) {
			continue
		}
		if hit, ok := filter.hits.lookup(e.id); ok {
			e.note = hit.Before + hit.Match + hit.After
		} else if !book.matches(e, s, filter.search) {
			continue
		}
		book.filtered = append(book.filtered, e)
	}
	return book.filtered
}

type transcript struct {
	sessions.Transcript
	id        string
	find      string
	hit       sessions.Hit
	typedOnly bool
	lastFrom  int
}

func sessionName(s sessions.Session) string {
	title := fallback(s.Nickname, fallback(s.Title, "未命名会话"))
	return strings.Join(strings.Fields(title), " ")
}
func readSessions(ctx context.Context) (*conversations, error) {
	book := &conversations{byID: map[string]sessions.Session{}}
	list := sessions.ForgottenOut(sessions.List(sessions.All))
	if extra := usage.GatewayBeside(list, sessions.All); extra.Len() > 0 {
		list = sessions.MergeExternal(list, extra.All())
	}
	book.marked, _ = labels.Read()
	folders := map[string]bool{}
	for _, s := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		id := stats.SessionID(s.Agent, s.ID)
		if id == "" {
			continue
		}
		if s.Gateway {
			id = "gateway-" + id
		}
		if _, ok := book.byID[id]; ok {
			continue
		}
		agent := fallback(s.App, s.Agent)
		note := contextAgentName(agent) + "  ·  " + sessionLast(s.Last)
		if s.Cwd != "" {
			note += "  ·  " + placeName(s.Cwd)
			if !folders[s.Cwd] {
				folders[s.Cwd] = true
				book.folders = append(book.folders, s.Cwd)
			}
		}
		book.indexLabels(id, &s)
		book.items = append(book.items, item{id, sessionName(s), note})
		book.byID[id] = s
		if !slices.Contains(book.agents, agent) {
			book.agents = append(book.agents, agent)
		}
	}
	slices.Sort(book.agents)
	slices.Sort(book.folders)
	return book, nil
}
func (book *conversations) indexLabels(id string, s *sessions.Session) {
	if book.marked.None() {
		return
	}
	var keys [8]labels.Ref
	refs := keys[:0]
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		refs = append(refs, labels.Ref{Agent: agent, ID: id})
		return true
	})
	if names := book.marked.OfAny(refs...); len(names) > 0 {
		if book.tags == nil {
			book.tags = make(map[string][]string)
		}
		book.tags[id] = names
	}
}

func (d *desktop) openConversation(id string) {
	d.showConversation(id, nil)
}

func (d *desktop) showConversation(id string, linked *sessions.Session) {
	d.linkedSession = linked
	d.resetBookNavigation()
	d.requestedSession = id
	d.visit("Sessions", "")
}

func (d *desktop) openActivityConversation(s *localConversation) {
	current := s.Session
	d.showConversation(s.hash(), &current)
}

func (d *desktop) fromUsage() bool {
	if len(d.previous) == 0 {
		return false
	}
	prev := d.previous[len(d.previous)-1]
	return prev.section == "01-Usage" || prev.section == "02-Requests"
}

func (d *desktop) loadConversations(force bool) {
	if force || d.books.stale || d.requestedSession != "" && d.books.busy {
		d.reader.stale = true
		force = true
	}
	if d.books.data == nil && d.linkedSession != nil && d.requestedSession != "" {
		// Open a linked conversation while the sidebar is being indexed.
		d.books.data = &conversations{}
		force = true
	}
	loadData(d, &d.books, force, readSessions)
	if force && d.phrase != "" {
		d.searchBook()
	}
}
func (d *desktop) clearReader() {
	if d.reader.stop != nil {
		d.reader.stop()
	}
	d.reader = dataset[transcript]{}
	d.readingID = ""
	d.sessionSub = ""
	d.readerList = transcriptList{}
}
func (d *desktop) readTranscript(id string, s sessions.Session) {
	var phrase string
	hit, matched := d.bookHit(id)
	if matched && d.sessionSub == "" {
		phrase = sessions.NeedleOf(d.phrase)
		d.locatedID = id
	} else {
		hit = sessions.Hit{}
	}
	d.startReader(id, s, phrase, hit)
}

// A search can finish after the selected transcript was opened. Reuse a
// loaded match in place. Ask Magpie for the matching chunk only when needed.
func (d *desktop) locateBookHit(id string, s sessions.Session) {
	if d.locatedID == id || d.sessionSub != "" || d.reader.busy {
		return
	}
	hit, ok := d.bookHit(id)
	if !ok {
		return
	}
	if tr := d.reader.data; tr != nil && tr.id == id && tr.From == 0 {
		matched := *tr
		matched.find, matched.hit = sessions.NeedleOf(d.phrase), hit
		matched.typedOnly = d.options.TypedOnly
		d.readerList.entry = nil
		d.readerList.index(&matched, d.options.SaidOnly, matched.find)
		if d.readerList.match >= 0 {
			d.reader.data = &matched
			d.locatedID = id
			return
		}
	}
	d.readTranscript(id, s)
}

func (d *desktop) startReader(id string, s sessions.Session, phrase string, hit sessions.Hit) {
	discardData(&d.reader)
	d.readingID = id
	d.readerList = transcriptList{}
	sub, typedOnly := d.sessionSub, d.options.TypedOnly
	loadData(d, &d.reader, true, func(ctx context.Context) (*transcript, error) {
		tr, err := readSessionTranscript(ctx, id, s, 0, phrase, sub)
		if err == nil {
			tr.hit = hit
			tr.typedOnly = typedOnly
		}
		return tr, err
	})
}

func readSessionTranscript(ctx context.Context, id string, s sessions.Session, from int, phrase, sub string) (*transcript, error) {
	// Magpie re-resolves the ID, even for old rankings without a file path.
	q := url.Values{"agent": {s.Agent}, "id": {s.ID}, "after": {strconv.Itoa(from)}}
	if sub != "" {
		q.Set("sub", sub)
	} else if phrase != "" && from == 0 {
		q.Set("find", phrase)
	}
	var tr sessions.Transcript
	if err := management.Call(ctx, "sessions/transcript", q, nil, &tr); err != nil {
		return nil, err
	}
	return &transcript{Transcript: tr, id: id, find: phrase, lastFrom: tr.From}, nil
}

func (book *conversations) includeLinked(extra *sessions.Session, id string) {
	if extra == nil || stats.SessionID(extra.Agent, extra.ID) != id {
		return
	}
	if _, ok := book.byID[id]; ok {
		return
	}
	if book.byID == nil {
		book.byID = make(map[string]sessions.Session)
	}
	book.byID[id] = *extra
	book.indexLabels(id, extra)
	book.grouped, book.catalog = nil, nil
	book.filter = conversationFilter{}
	book.selectionChecked = false
	note := contextAgentName(extra.Agent) + "  ·  " + sessionLast(extra.Last)
	book.items = append([]item{{id, sessionName(*extra), note}}, book.items...)
	agent := fallback(extra.App, extra.Agent)
	if !slices.Contains(book.agents, agent) {
		book.agents = append(book.agents, agent)
		slices.Sort(book.agents)
	}
	if extra.Cwd != "" && !slices.Contains(book.folders, extra.Cwd) {
		book.folders = append(book.folders, extra.Cwd)
		slices.Sort(book.folders)
	}
}

func (d *desktop) sessionView(c *ui.Context, book *conversations) {
	d.updateSessionSpeeds(c)
	if d.linkedSession != nil {
		book.includeLinked(d.linkedSession, fallback(d.requestedSession, d.sessionMenu.selected))
		if !d.books.busy {
			d.linkedSession = nil
		}
	}
	if id := d.requestedSession; id != "" {
		if _, ok := book.byID[id]; !ok {
			if _, exists := book.byID["gateway-"+id]; exists {
				id = "gateway-" + id
			} else if d.books.busy {
				indexProgress(c, "正在定位会话…")
				return
			}
		}
		if _, ok := book.byID[id]; !ok {
			empty(c, "当前可读会话中未找到该请求的正文")
			row(c, 44).Gap(10).Children(func() {
				button(c, "返回", true, func() { d.back(false) })
				button(c, "查看全部会话", false, func() { d.requestedSession = "" })
				button(c, "读取权限", false, func() { d.visit("Advanced", "会话权限") })
			})
			return
		}
		d.sessionMenu = collection{selected: id}
		d.requestedSession = ""
	}
	open := func(id string) {
		d.sessionSub = ""
		d.readTranscript(id, book.byID[id])
	}
	w, _ := c.Size()
	width := min(274, max(178, w*.225))
	d.bookPane(c, book, width, open, func(id string) {
		if id == "" {
			if d.books.busy {
				indexProgress(c, "正在读取会话…")
				return
			}
			if d.bookHits.busy || d.otherHits.busy || !d.searchDue.IsZero() {
				indexProgress(c, "正在查找正文…")
				return
			}
			empty(c, "未找到匹配的会话")
			if len(book.items) == 0 {
				button(c, "管理读取权限", false, func() { d.visit("Advanced", "会话权限") })
			} else {
				button(c, "清除筛选", false, d.resetBookNavigation)
			}
			return
		}
		s := book.byID[id]
		if id != d.readingID && d.win != nil && (!d.books.busy || d.linkedSession != nil) && (d.phrase == "" || id == d.sessionMenu.selected) {
			open(id)
		} else if id == d.readingID && d.reader.stale && !d.books.busy && !d.reader.busy {
			d.refreshTranscript(id, s)
		} else if id == d.readingID {
			d.locateBookHit(id, s)
		}
		line := contextAgentName(fallback(s.App, s.Agent))
		if s.Cwd != "" {
			line += "   /   " + filepath.Base(s.Cwd)
		}
		if len(s.Models) > 0 {
			line += "   /   " + s.Models[0].Model
		}
		if tags := book.tags[id]; len(tags) > 0 {
			line += "   /   " + strings.Join(tags, " · ")
		}
		titleRow(c, sessionName(s), line, func() {
			d.resumeButton(c, s, true)
			moreMenu(c, "会话更多操作", func(m *ui.Menu) { d.conversationMenu(m, s, book.tags[id]) })
		})
		rule(c)
		if len(s.Subagents) > 0 {
			choices := []namedValue{{"", "主会话"}}
			for _, sub := range s.Subagents {
				choices = append(choices, namedValue{sub.ID, fallback(sub.Title, fallback(sub.Kind, sub.ID))})
			}
			row(c, 46).Gap(14).Children(func() {
				label(c, "子 Agent", 14, body)
				flex(selectValue(c, "会话分支", d.sessionSub, choices, func(value string) {
					d.sessionSub = value
					d.readTranscript(id, s)
				}))
			})
		}
		if id != d.readingID {
			scrollPage(c, "session-info", func() {
				keyValue(c, "最后活动", s.Last.Local().Format("2006-01-02 15:04:05"))
				keyValue(c, "工作目录", s.Cwd)
				keyValue(c, "模型数", number(len(s.Models)))
				button(c, "打开会话正文", true, func() { open(id) }).MarginTop(20)
			})
		} else if d.reader.data == nil && (d.reader.busy || d.reader.issue != "") {
			scrollPage(c, "reader-status", func() {
				if d.reader.busy {
					empty(c, "正在读取会话…")
					return
				}
				paragraph(c, d.reader.issue)
				button(c, "重新读取", false, func() { d.readTranscript(id, s) })
			})
		} else if tr := d.reader.data; tr != nil && tr.id == id {
			if d.reader.issue != "" {
				linkRow(c, "重新读取", d.reader.issue, func() { d.refreshTranscript(id, s) })
			}
			d.parts(c, s, tr)
		}
		rule(c)
		row(c, 48).Gap(10).Children(func() {
			whole := s.Conversation()
			flex(action(c, "会话用量详情", func() { d.sessionDetails(s, book.tags[id]) })).Height(36).Gap(10).Justify(ui.Start).Tooltip("会话详情   ·   " + number(d.sessionTokens(whole.Tokens)) + " Token").Children(func() {
				icon(c, "details", 16, body)
				label(c, shortNum(d.sessionTokens(whole.Tokens))+" Token", 14, ink)
				label(c, sessionCost(whole.Cost, whole.Unpriced > 0), 14, body)
			})
			button(c, "上下文", false, func() { d.openSessionContext(&localConversation{Session: s}) })
			button(c, "会话请求", false, func() {
				d.requests(stats.Query{Period: usage.All, Session: stats.SessionID(s.Agent, s.ID)})
			})
		})
	})
}

func (d *desktop) refreshTranscript(id string, s sessions.Session) {
	if d.sessionSub != "" && !slices.ContainsFunc(s.Subagents, func(sub sessions.Subagent) bool { return sub.ID == d.sessionSub }) {
		d.sessionSub = ""
		d.readTranscript(id, s)
		return
	}
	previous := d.reader.data
	if previous == nil {
		d.readTranscript(id, s)
		return
	}
	d.loadTranscriptTail(s, previous, previous.lastFrom)
}
