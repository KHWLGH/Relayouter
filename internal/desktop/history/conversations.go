package history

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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Conversations struct {
	limit            int
	more, reveal     bool
	Items            []widgets.Item
	ByID             map[string]sessions.Session
	aliases          map[string]string
	agents           []string
	folders          []string
	Marked           labels.View
	Tags             map[string][]string
	older            map[string]bool
	bodyHits         int
	olderHits        int
	searchText       map[string]string
	lastScope        *sessionSearchScope
	filter           ConversationFilter
	filtered         []widgets.Item
	Grouped          []widgets.Item
	relations        *sessionFamily
	tree             *sessionTree
	embedded         map[string][]subagentEntry
	menus            map[string]*subagentMenu
	catalog          []widgets.Item
	withProjects     bool
	suggested        *SessionHits
	cursor           int
	selectionChecked bool
	moves            map[string]CodexChange
	empty            []sessions.Session
	maintenance      *sessionMaintenance
}

type ConversationFilter struct {
	Agent, Folder, Label, Search string
	Hits                         *SessionHits
}

// The Agents page and gateway qualify a client with @wsl:<distribution>.
// Native files use separate fields. Keep the file agent and session ID
// untouched for transcripts, labels and Magpie's index, including #profiles.
type sessionClient struct{ app, distro string }

func parseSessionClient(id string) sessionClient {
	app, distro, _ := strings.Cut(id, "@wsl:")
	return sessionClient{app, distro}
}

func clientOf(s *sessions.Session) sessionClient {
	client := parseSessionClient(s.Agent)
	if s.App != "" {
		app := parseSessionClient(s.App)
		client.app = app.app
		if app.distro != "" {
			client.distro = app.distro
		}
	}
	if s.WSL != "" {
		client.distro = s.WSL
	}
	return client
}

func (client sessionClient) id() string {
	if client.distro != "" {
		return client.app + "@wsl:" + client.distro
	}
	return client.app
}

func (client sessionClient) name() string { return widgets.ContextAgentName(client.id()) }

func (book *Conversations) family() *sessionFamily {
	if book.relations == nil {
		book.relations = buildSessionFamily(book, book.Items)
	}
	return book.relations
}

// Metadata is immutable within a catalog. Fold case once per row, not on
// every keystroke. Keep field boundaries so a query cannot join two fields.
// Only the metadata already visible to this catalog is retained, never the
// text of a transcript or a search hit.
func (book *Conversations) matches(e widgets.Item, search string) bool {
	if search == "" {
		return true
	}
	if text, ok := book.searchText[e.ID]; ok {
		return strings.Contains(text, search)
	}
	s := book.ByID[e.ID]
	var buf strings.Builder
	buf.Grow(len(e.Name) + len(e.Note) + len(s.Cwd) + len(s.ID) + 64)
	add := func(v string) {
		if v != "" {
			buf.WriteString(v)
			buf.WriteByte(0)
		}
	}
	add(e.Name)
	add(e.Note)
	add(s.Cwd)
	if s.Title != e.Name {
		add(s.Title)
	}
	add(s.Nickname)
	add(s.ID)
	add(s.App)
	add(s.Agent)
	for _, tag := range book.Tags[e.ID] {
		add(tag)
	}
	for _, model := range s.Conversation().Models {
		add(model.Model)
	}
	for _, sub := range s.Subagents {
		add(sub.Title)
		add(sub.Kind)
		add(sub.ID)
	}
	text := strings.ToLower(buf.String())
	if book.searchText == nil {
		book.searchText = make(map[string]string, len(book.Items))
	}
	book.searchText[e.ID] = text
	return strings.Contains(text, search)
}

// Cache the rows until the query, search results or catalog changes. Keeping
// the catalog intact lets the next keystroke immediately search all titles.
func (book *Conversations) Rows(filter ConversationFilter) []widgets.Item {
	if book.filter == filter {
		if filter == (ConversationFilter{}) {
			return book.Items
		}
		return book.filtered
	}
	book.filter = filter
	book.bodyHits, book.olderHits = 0, 0
	book.maintenance = nil
	book.selectionChecked = false
	if filter == (ConversationFilter{}) {
		book.clearTree()
		clear(book.filtered)
		book.filtered = book.filtered[:0]
		return book.Items
	}
	query := strings.ToLower(strings.TrimSpace(filter.Search))
	client := parseSessionClient(filter.Agent)
	// Consecutive prefixes often return the same thousands of project rows.
	// Compare before overwriting each slot, including body excerpts, so an
	// unchanged result can keep its family and project indexes.
	previous := book.filtered
	same := book.tree != nil && book.tree.searching && filter.Search != ""
	book.filtered = book.filtered[:0]
	for _, e := range book.Items {
		if filter.Agent != "" || filter.Folder != "" {
			s := book.ByID[e.ID]
			if filter.Agent != "" && clientOf(&s) != client || filter.Folder != "" && s.Cwd != filter.Folder {
				continue
			}
		}
		if filter.Label != "" && !slices.Contains(book.Tags[e.ID], filter.Label) {
			continue
		}
		if hit, ok := filter.Hits.Lookup(e.ID); ok {
			book.bodyHits++
			if book.older[e.ID] {
				book.olderHits++
			}
			e.Note = hit.Before + hit.Match + hit.After
		} else if !book.matches(e, query) {
			continue
		}
		if i := len(book.filtered); same && (i >= len(previous) || previous[i] != e) {
			same = false
		}
		book.filtered = append(book.filtered, e)
	}
	if len(book.filtered) < len(previous) {
		clear(previous[len(book.filtered):])
	}
	if !same || len(previous) != len(book.filtered) {
		book.clearTree()
	} else {
		tree := book.tree
		tree.hiddenID = ""
		book.catalog = nil
		if len(tree.folded)+len(tree.closed) > 0 {
			clear(tree.folded)
			clear(tree.closed)
			book.Grouped = nil
		}
	}
	return book.filtered
}

type Transcript struct {
	sessions.Transcript
	ID        string
	find      string
	hit       sessions.Hit
	TypedOnly bool
	LastFrom  int
}

func ReadSessions(ctx context.Context) (*Conversations, error) {
	return readSessionPage(ctx, sessions.All)
}

// Fetch one extra record from each source to distinguish an exact page
// boundary from truncated history. Rebuild the combined snapshot so a newly
// available native session can take the place of a gateway-only record.
func readSessionPage(ctx context.Context, limit int) (*Conversations, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	list := sessions.List(limit + 1)
	book, err := catalogPage(ctx, list, limit)
	if err != nil {
		return nil, err
	}
	book.discoverMaintenance(ctx)
	return book, ctx.Err()
}

func catalogSessions(ctx context.Context, list []sessions.Session) (*Conversations, error) {
	return catalogPage(ctx, list, max(sessions.All, len(list)))
}

func catalogPage(ctx context.Context, list []sessions.Session, limit int) (*Conversations, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	book := &Conversations{ByID: map[string]sessions.Session{}, aliases: map[string]string{}, limit: limit, more: len(list) > limit}
	list = sessions.ForgottenOut(list[:min(len(list), limit)])
	usage.ClaudeSides(list)
	if extra := usage.GatewayBeside(list, limit+1); extra.Len() > 0 {
		book.more = book.more || extra.Len() > limit
		list = sessions.MergeExternal(list, extra.All()[:min(extra.Len(), limit)])
	}
	book.Marked, _ = labels.Read()
	if err := book.addRows(ctx, list); err != nil {
		return nil, err
	}
	book.family()
	return book, nil
}

func (book *Conversations) addRows(ctx context.Context, list []sessions.Session) error {
	book.lastScope = nil
	folders := make(map[string]bool, len(book.folders))
	for _, path := range book.folders {
		folders[path] = true
	}
	for _, s := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		id := stats.SessionID(s.Agent, s.ID)
		if id == "" {
			continue
		}
		if s.Gateway {
			id = "gateway-" + id
		}
		if _, ok := book.ByID[id]; ok {
			continue
		}
		agent := clientOf(&s).id()
		note := widgets.ContextAgentName(agent) + "  " + widgets.SessionLast(s.Last)
		if s.Cwd != "" {
			note += "  " + sessionstats.PlaceName(s.Cwd)
			if !folders[s.Cwd] {
				folders[s.Cwd] = true
				book.folders = append(book.folders, s.Cwd)
			}
		}
		book.indexLabels(id, &s)
		book.indexAliases(id, &s)
		book.Items = append(book.Items, widgets.Item{ID: id, Name: widgets.SessionName(s), Note: note})
		book.ByID[id] = s
		if !slices.Contains(book.agents, agent) {
			book.agents = append(book.agents, agent)
		}
	}
	slices.Sort(book.agents)
	slices.Sort(book.folders)
	return nil
}

func (book *Conversations) indexLabels(id string, s *sessions.Session) {
	if names := sessionLabelNames(book.Marked, s); len(names) > 0 {
		if book.Tags == nil {
			book.Tags = make(map[string][]string)
		}
		book.Tags[id] = names
	}
}

func sessionLabelNames(view labels.View, s *sessions.Session) []string {
	if view.None() {
		return nil
	}
	var keys [8]labels.Ref
	refs := keys[:0]
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		refs = append(refs, labels.Ref{Agent: agent, ID: id})
		return true
	})
	return view.OfAny(refs...)
}

func (d *Browser) OpenConversation(id string) {
	if row := d.Books.Data.ResolveID(id); row != "" {
		id = row
	} else if s, ok := d.SessionByHash(id); ok {
		d.showConversation(stats.SessionID(s.Agent, s.ID), &s)
		return
	}
	d.showConversation(id, nil)
}

func (d *Browser) showConversation(id string, linked *sessions.Session) {
	d.LinkedSession = linked
	d.ResetBookNavigation()
	d.RequestedSession = id
	d.Host.Visit("Sessions", "")
}

func (d *Browser) OpenActivityConversation(s *sessionstats.LocalConversation) {
	current := s.Session
	d.showConversation(s.Hash(), &current)
}

func (d *Browser) FromUsage() bool {
	if len(d.Previous) == 0 {
		return false
	}
	prev := d.Previous[len(d.Previous)-1]
	return prev.Section == "01-Usage" || prev.Section == "02-Requests"
}

func (d *Browser) LoadConversations(force bool) {
	d.loadConversations(force, false)
}

func (d *Browser) loadConversations(force, earlier bool) {
	limit := sessions.All
	if book := d.Books.Data; book != nil {
		limit = max(limit, book.limit)
		if earlier {
			if !book.more || d.Books.Busy {
				return
			}
			limit += sessions.All
		}
	}
	if force || d.Books.Stale || d.RequestedSession != "" && d.Books.Busy {
		d.Reader.Stale = true
		force = true
	}
	if d.Books.Data == nil && d.LinkedSession != nil && d.RequestedSession != "" {
		// Open a linked conversation while the sidebar is being indexed.
		d.Books.Data = &Conversations{}
		force = true
	}
	core.LoadData(d.Runtime, &d.Books, force, func(ctx context.Context) (*Conversations, error) {
		book, err := readSessionPage(ctx, limit)
		if book != nil {
			book.reveal = earlier
		}
		return book, err
	})
	if force && d.Phrase != "" {
		// Cancel both workers and remove their excerpts before showing a
		// refreshed catalog, even if the replacement query fails.
		core.DiscardData(&d.BookHits)
		core.DiscardData(&d.OtherHits)
		d.LocatedID = ""
		d.searchBook()
	}
}

func (d *Browser) ClearReader() {
	d.readerPositions = nil
	d.CloseReaderSearch()
	if d.Reader.Stop != nil {
		d.Reader.Stop()
	}
	d.Reader = core.Dataset[Transcript]{}
	d.ReadingID = ""
	d.SessionSub = ""
	d.ReaderList = transcriptList{}
}

func (d *Browser) readTranscript(id string, s sessions.Session) {
	var phrase string
	hit, matched := d.bookHit(id)
	if matched && d.SessionSub == "" {
		phrase = sessions.NeedleOf(d.Phrase)
		d.LocatedID = id
	} else {
		hit = sessions.Hit{}
	}
	d.startReader(id, s, phrase, hit)
}

// A search can finish after the selected transcript was opened. Reuse a
// loaded match in place. Ask Magpie for the matching chunk only when needed.
func (d *Browser) locateBookHit(id string, s sessions.Session) {
	if d.LocatedID == id || d.SessionSub != "" || d.Reader.Busy || d.findMessage.open {
		return
	}
	hit, ok := d.bookHit(id)
	if !ok {
		return
	}
	if tr := d.Reader.Data; tr != nil && tr.ID == id && tr.From == 0 {
		matched := *tr
		matched.find, matched.hit = sessions.NeedleOf(d.Phrase), hit
		matched.TypedOnly = d.Options.TypedOnly
		d.ReaderList.Entry = nil
		d.ReaderList.index(&matched, d.Options.SaidOnly, matched.find)
		if d.ReaderList.Match >= 0 {
			d.Reader.Data = &matched
			d.LocatedID = id
			return
		}
	}
	d.readTranscript(id, s)
}

func (d *Browser) startReader(id string, s sessions.Session, phrase string, hit sessions.Hit) {
	d.rememberReader()
	d.CloseReaderSearch()
	core.DiscardData(&d.Reader)
	d.ReadingID = id
	d.ReaderList = transcriptList{}
	sub, typedOnly := d.SessionSub, d.Options.TypedOnly
	core.LoadData(d.Runtime, &d.Reader, true, func(ctx context.Context) (*Transcript, error) {
		tr, err := ReadSessionTranscript(ctx, id, s, 0, phrase, sub)
		if err == nil {
			tr.hit = hit
			tr.TypedOnly = typedOnly
		}
		return tr, err
	})
}

func ReadSessionTranscript(ctx context.Context, id string, s sessions.Session, from int, phrase, sub string) (*Transcript, error) {
	// Magpie re-resolves the ID, even for old rankings without a file path.
	q := url.Values{"agent": {s.Agent}, "id": {s.ID}, "after": {strconv.Itoa(from)}}
	if sub != "" {
		q.Set("sub", sub)
	} else if phrase != "" && from == 0 {
		q.Set("find", phrase)
	}
	var tr sessions.Transcript
	if err := magpieapi.Local.Call(ctx, "sessions/transcript", q, nil, &tr); err != nil {
		return nil, err
	}
	return &Transcript{Transcript: tr, ID: id, find: phrase, LastFrom: tr.From}, nil
}

func (book *Conversations) IncludeLinked(extra *sessions.Session, id string) {
	if extra == nil || id == "" || extra.Agent == "" || stats.SessionID(extra.Agent, extra.ID) != id {
		return
	}
	if book.ResolveID(id) != "" {
		return
	}
	if book.ByID == nil {
		book.ByID = make(map[string]sessions.Session)
	}
	book.ByID[id] = *extra
	book.lastScope = nil
	book.relations, book.embedded, book.menus = nil, nil, nil
	book.indexAliases(id, extra)
	book.indexLabels(id, extra)
	book.maintenance = nil
	book.clearTree()
	book.filter = ConversationFilter{}
	book.selectionChecked = false
	agent := clientOf(extra).id()
	note := widgets.ContextAgentName(agent) + "  " + widgets.SessionLast(extra.Last)
	book.Items = append([]widgets.Item{{ID: id, Name: widgets.SessionName(*extra), Note: note}}, book.Items...)
	if !slices.Contains(book.agents, agent) {
		book.agents = append(book.agents, agent)
		slices.Sort(book.agents)
	}
	if extra.Cwd != "" && !slices.Contains(book.folders, extra.Cwd) {
		book.folders = append(book.folders, extra.Cwd)
		slices.Sort(book.folders)
	}
}

func (d *Browser) SessionView(c *ui.Context, book *Conversations) {
	d.updateSessionSpeeds(c)
	book.IncludeSearchHits(d.BookHits.Data)
	book.IncludeSearchHits(d.OtherHits.Data)
	if d.LinkedSession != nil {
		book.IncludeLinked(d.LinkedSession, widgets.Fallback(d.RequestedSession, d.SessionMenu.Selected))
		if !d.Books.Busy {
			d.LinkedSession = nil
		}
	}
	if d.RequestedSession != "" {
		id := book.ResolveID(d.RequestedSession)
		if id == "" && d.Books.Busy {
			IndexProgress(c, "正在定位会话…")
			return
		}
		if id == "" {
			widgets.Empty(c, "当前可读会话中未找到该请求的正文")
			if book.more {
				d.earlierSessions(c)
			}
			widgets.Row(c, 44).Gap(10).Children(func() {
				widgets.Button(c, "返回", true, func() { d.Host.Back(false) })
				widgets.Button(c, "查看全部会话", false, func() { d.RequestedSession = "" })
				widgets.Button(c, "读取权限", false, func() { d.Host.Visit("Advanced", "会话权限") })
			})
			return
		}
		d.SessionMenu = core.Collection{Selected: id}
		if d.ReadingID == id && d.SessionSub != "" {
			d.ClearReader()
		}
		d.revealThread(book, sessionLocation{id: id})
		d.RequestedSession = ""
	}
	if book.reveal {
		book.reveal = false
		d.revealThread(book, d.location(d.SessionMenu.Selected))
	}
	open := func(id string) {
		d.SessionSub = ""
		d.readTranscript(id, book.ByID[id])
	}
	projectWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T("项目"), Font: c.Theme().Font, Size: 13})
	width := min(258, max(178, d.ContentWidth*.29, projectWidth+114))
	d.bookPane(c, book, width, open, func(id string) {
		if id == "" {
			if d.Books.Busy {
				IndexProgress(c, "正在读取会话…")
				return
			}
			if d.BookHits.Busy || d.OtherHits.Busy || !d.SearchDue.IsZero() {
				IndexProgress(c, "正在查找正文…")
				return
			}
			widgets.EmptyPage(c).Children(func() {
				if len(book.Items) == 0 {
					widgets.EmptyScene(c, widgets.TrainSeats, "未找到匹配的会话")
					widgets.Button(c, "管理读取权限", false, func() { d.Host.Visit("Advanced", "会话权限") })
				} else {
					widgets.EmptyScene(c, widgets.WindblownPages, "未找到匹配的会话")
					widgets.Button(c, "清除筛选", false, d.ResetBookNavigation)
				}
			})
			return
		}
		s := book.ByID[id]
		if id != d.ReadingID && d.Win != nil && (!d.Books.Busy || d.LinkedSession != nil) && (d.Phrase == "" || id == d.SessionMenu.Selected) {
			open(id)
		} else if id == d.ReadingID && d.Reader.Stale && !d.Books.Busy && !d.Reader.Busy {
			d.refreshTranscript(id, s)
		} else if id == d.ReadingID {
			d.locateBookHit(id, s)
		}
		line := clientOf(&s).name()
		if s.Cwd != "" {
			line += "   /   " + filepath.Base(s.Cwd)
		}
		if len(s.Models) > 0 {
			line += "   /   " + s.Models[0].Model
		}
		if tags := book.Tags[id]; len(tags) > 0 {
			line += "   /   " + strings.Join(tags, "，")
		}
		current := d.location(id)
		if current.sub != "" {
			line = i18n.T("子 Agent") + "  /  " + widgets.SessionName(s)
		}
		widgets.RawTitleRow(c, book.locationName(current), line, func() {
			if id == d.ReadingID && d.Reader.Data != nil {
				widgets.Tip(c, widgets.Action(c, "会话内查找", d.OpenReaderSearch).Size(28, 32), "在当前会话中查找   Ctrl + Shift + F").Children(func() {
					ui.Icon(c, widgets.SearchIcon).Size(16, 16).TextColor(widgets.Ink)
				})
			}
			if current.sub == "" {
				d.resumeButton(c, s, true)
				widgets.MoreMenu(c, "会话更多操作", func(m *ui.Menu) { d.conversationMenu(m, s, book.Tags[id]) })
			} else {
				widgets.MoreMenu(c, "子 Agent 更多操作", func(m *ui.Menu) {
					if m.Item(i18n.T("返回所属会话")).Chosen() {
						d.followThread(book, sessionLocation{id: id})
					}
					if m.Item(i18n.T("复制子 Agent ID")).Chosen() {
						d.CopyText(current.sub)
					}
					if m.Item(i18n.T("所属会话详情")).Chosen() {
						d.sessionDetails(s, book.Tags[id])
					}
				})
			}
		})
		widgets.Rule(c)
		d.threadBar(c, book, id)
		if id != d.ReadingID {
			widgets.ScrollPage(c, "session-info", func() {
				if !s.Last.IsZero() {
					widgets.KeyValue(c, "最后活动", s.Last.In(widgets.DisplayZone()).Format("2006-01-02 15:04:05"))
				}
				widgets.KeyValue(c, "工作目录", s.Cwd)
				widgets.KeyValue(c, "模型数", widgets.Number(len(s.Models)))
				widgets.Button(c, "打开会话正文", true, func() { open(id) }).MarginTop(20)
			})
		} else if d.Reader.Data == nil && (d.Reader.Busy || d.Reader.Issue != "") {
			widgets.ScrollPage(c, "reader-status", func() {
				if d.Reader.Busy {
					widgets.Empty(c, "正在读取会话…")
					return
				}
				widgets.Paragraph(c, d.Reader.Issue)
				widgets.Button(c, "重新读取", false, func() { d.readTranscript(id, s) })
			})
		} else if tr := d.Reader.Data; tr != nil && tr.ID == id {
			if d.Reader.Issue != "" {
				widgets.LinkRow(c, "重新读取", d.Reader.Issue, func() { d.refreshTranscript(id, s) })
			}
			d.parts(c, s, tr)
		}
		widgets.Rule(c)
		widgets.Row(c, 40).Gap(7).Children(func() {
			whole := s.Conversation()
			tip := i18n.F("会话详情 %s Token", widgets.Number(d.sessionTokens(whole.Tokens)))
			if current.sub != "" {
				tip = i18n.F("用量、上下文和请求均来自所属会话「%s」", widgets.SessionName(s))
			}
			widgets.RawTip(c, widgets.Flex(widgets.TextAction(c, "会话用量详情", func() { d.sessionDetails(s, book.Tags[id]) })).Height(36).Gap(10).Justify(ui.Start), tip).Children(func() {
				widgets.Icon(c, "details", 16, widgets.Body)
				if current.sub != "" {
					widgets.Label(c, "所属会话", 13, widgets.Body)
					if d.ContentWidth < 740 {
						return
					}
				}
				widgets.Label(c, widgets.ShortNum(d.sessionTokens(whole.Tokens))+" Token", 14, widgets.Ink)
				widgets.Label(c, widgets.SessionCost(whole.Cost, whole.Unpriced > 0), 14, widgets.Body)
			})
			openContext := func() { d.Host.OpenSessionContext(&sessionstats.LocalConversation{Session: s}) }
			remaining := d.ContentWidth - width - widgets.PaneGap(d.ContentWidth) - 184
			if widgets.FitsChoices(c, widgets.Values([]string{"上下文", "会话请求"}), remaining) {
				widgets.Button(c, "上下文", false, openContext)
			} else {
				widgets.Quick(c, "上下文", "上下文", openContext)
			}
			widgets.Button(c, "会话请求", false, func() {
				d.Host.Requests(stats.Query{Period: usage.All, Session: sessionstats.SessionHashes(&s)})
			})
		})
	})
}

func (d *Browser) refreshTranscript(id string, s sessions.Session) {
	if d.SessionSub != "" && !slices.ContainsFunc(s.Subagents, func(sub sessions.Subagent) bool { return sub.ID == d.SessionSub }) {
		d.SessionSub = ""
		d.readTranscript(id, s)
		return
	}
	previous := d.Reader.Data
	if previous == nil {
		d.readTranscript(id, s)
		return
	}
	d.loadTranscriptTail(s, previous, previous.LastFrom)
}

func (d *Browser) OpenAgentHistory(id string) {
	d.RequestedSession = ""
	d.ResetBookNavigation()
	d.SessionAgent = id
	d.Host.Visit("Sessions", "")
}
