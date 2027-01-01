package history

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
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
	plain := unescapeSession(text)
	return plain != text && holds(plain)
}

func unescapeSession(text string) string {
	return sessionEscapes.ReplaceAllStringFunc(text, func(run string) string {
		value, err := url.PathUnescape(run)
		if err != nil || !utf8.ValidString(value) {
			return run
		}
		return value
	})
}

type bookNavigation struct {
	SessionAgent, sessionFolder, sessionLabel string
	Phrase                                    string
	LocatedID                                 string
	SearchDue                                 time.Time
	BookHits, OtherHits                       core.Dataset[SessionHits]
	SessionRates                              SessionSpeeds
	BookSelection                             map[string]bool
	selectionAnchor                           string
	smallPick                                 smallSelection
	ClosedProjects                            map[string]bool
	expandedThreads                           map[string]bool
	relationOrigin                            sessionLocation
}

type SessionHits struct {
	Phrase   string
	Matches  map[string]sessions.Hit
	Ordered  []string
	Status   string
	indexing bool
	partial  bool
	cut      bool
	retry    time.Time
	refs     map[string]sessionRef
	pending  *olderMatches
	missing  int
}

func (d *Browser) bookHit(id string) (sessions.Hit, bool) {
	if hit, ok := d.BookHits.Data.Lookup(id); ok {
		return hit, true
	}
	return d.OtherHits.Data.Lookup(id)
}

func (h *SessionHits) Lookup(id string) (sessions.Hit, bool) {
	if h == nil {
		return sessions.Hit{}, false
	}
	match, ok := h.Matches[strings.TrimPrefix(id, "gateway-")]
	return match, ok
}

// The same endpoint as Magpie searches the local index and gateway-only
// sessions, including turns where an agent added context to a user message.
func FindSessions(ctx context.Context, phrase, agent string, typed bool) (*SessionHits, error) {
	q := url.Values{"agent": {widgets.Fallback(agent, sessions.EveryAgent)}, "q": {phrase}}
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
	if err := magpieapi.Local.Call(ctx, "sessions/search", q, nil, &result); err != nil {
		return nil, err
	}
	h := &SessionHits{Phrase: phrase, Matches: make(map[string]sessions.Hit, len(result.Hits)), refs: make(map[string]sessionRef, len(result.Hits))}
	for _, m := range result.Hits {
		ref := sessionRef{widgets.Fallback(m.Agent, agent), m.ID}
		if ref.id == "" || ref.agent == "" || ref.agent == sessions.EveryAgent {
			continue
		}
		id := stats.SessionID(ref.agent, ref.id)
		h.Matches[id], h.refs[id] = m.Hit, ref
	}
	h.indexing = result.Listing || result.Indexed < result.Listed
	h.cut, h.partial = result.Cut, result.Cut || result.Unread
	switch {
	case result.Listing:
		h.Status = "正在整理会话索引…"
	case h.indexing:
		h.Status = fmt.Sprintf("已索引 %d / %d", result.Indexed, result.Listed)
	case result.Cut:
		h.Status = fmt.Sprintf("已查找 %d / %d", result.Searched, result.Total)
	case result.Unread:
		h.Status = "仅能查找网关记录"
	default:
		h.Status = fmt.Sprintf("正文匹配 %d 个会话", len(h.Matches))
	}
	if h.indexing {
		h.retry = time.Now().Add(3 * time.Second)
	}
	return h, nil
}

// A display app can use multiple agents' files, and a single file agent
// may hold several apps. Capture the selection before starting a search
// so that adding a linked session cannot race the worker.
type sessionSearchScope struct {
	agents  []string
	own     map[string]bool
	outside map[string]int
	app     string
	book    *Conversations
	known   map[string]bool
}

func (scope sessionSearchScope) shared() bool {
	return len(scope.agents) > 1 || scope.outside[scope.agents[0]] > 0
}

func (book *Conversations) searchScope(app string) sessionSearchScope {
	// The two searches share an immutable snapshot until a batch is added
	// or an app changes. Replacing the pointer leaves live workers untouched.
	if book != nil && book.lastScope != nil && book.lastScope.app == app {
		return *book.lastScope
	}
	scope := sessionSearchScope{app: app, agents: []string{app}}
	if book == nil {
		return scope
	}
	if book.more {
		// The worker only compares this pointer. Read the ID set here,
		// before the UI can insert a linked conversation or another result.
		scope.book = book
		scope.known = make(map[string]bool, len(book.ByID))
		for id := range book.ByID {
			scope.known[strings.TrimPrefix(id, "gateway-")] = true
		}
	}
	if app == "" {
		book.lastScope = &scope
		return scope
	}
	scope.agents = nil
	scope.own, scope.outside = make(map[string]bool), make(map[string]int)
	client := parseSessionClient(app)
	addSource := func(source string) {
		if !slices.Contains(scope.agents, source) {
			scope.agents = append(scope.agents, source)
		}
	}
	for id, s := range book.ByID {
		if clientOf(&s) != client {
			scope.outside[s.Agent]++
			continue
		}
		scope.own[strings.TrimPrefix(id, "gateway-")] = true
		addSource(s.Agent)
	}
	if len(scope.agents) == 0 || book.more && (client.distro != "" || client.app == "claude-desktop") {
		// A truncated page may have no files from this distro or app yet.
		// Search the gateway ID as well as the underlying file source.
		addSource(app)
		addSource(client.app)
		if client.app == "claude-desktop" {
			addSource("claude")
		}
	}
	slices.Sort(scope.agents)
	book.lastScope = &scope
	return scope
}

func (scope sessionSearchScope) find(ctx context.Context, phrase string, typed, other bool) (*SessionHits, error) {
	h, err := scope.search(ctx, phrase, typed, other)
	if err != nil {
		return nil, err
	}
	if scope.book != nil {
		if err := scope.collectOlder(ctx, h, other); err != nil {
			return nil, err
		}
	}
	h.refs = nil
	return h, ctx.Err()
}

func (scope sessionSearchScope) search(ctx context.Context, phrase string, typed, other bool) (*SessionHits, error) {
	if other {
		if scope.shared() || scope.book != nil {
			return findOtherSessions(ctx, phrase, "", typed, scope.own, scope.app)
		}
		return FindOtherSessions(ctx, phrase, scope.agents[0], typed)
	}
	if !scope.shared() {
		return FindSessions(ctx, phrase, scope.agents[0], typed)
	}
	out := &SessionHits{Phrase: phrase, Matches: make(map[string]sessions.Hit), refs: make(map[string]sessionRef)}
	for _, agent := range scope.agents {
		hits, err := FindSessions(ctx, phrase, agent, typed)
		if err != nil {
			return nil, err
		}
		for id, hit := range hits.Matches {
			if scope.own[id] || scope.book != nil && !scope.known[id] {
				out.Matches[id] = hit
				out.refs[id] = hits.refs[id]
			}
		}
		if hits.indexing {
			out.indexing, out.retry = true, hits.retry
		}
		out.partial = out.partial || hits.partial
		// Search stops at a per-file-agent limit. Newer CLI matches can
		// otherwise fill it before a Desktop session is reached.
		// If the first page has no rows for this client, reserve room for
		// one result page beyond the newer sessions from other clients.
		if hits.cut && (scope.book != nil || scope.outside[agent] > 0 && len(out.Matches) < len(scope.own)) {
			limit := len(scope.own) + scope.outside[agent]
			if scope.book != nil {
				limit += 100
			}
			found, err := indexedSessions(ctx, phrase, agent, "", typed, limit)
			if err != nil {
				return nil, err
			}
			for _, row := range found.Hits {
				id := stats.SessionID(row.Session.Agent, row.Session.ID)
				if scope.own[id] || scope.book != nil && !scope.known[id] && clientOf(&row.Session) == parseSessionClient(scope.app) {
					out.Matches[id] = row.Hit
					out.refs[id] = sessionRef{row.Session.Agent, row.Session.ID}
				}
			}
			if found.Listing || found.Indexed < found.Total {
				out.indexing = true
				out.retry = time.Now().Add(3 * time.Second)
			}
		}
	}
	out.Status = fmt.Sprintf("正文匹配 %d 个会话", len(out.Matches))
	if out.indexing {
		out.Status = "正在整理会话索引…"
	} else if out.partial {
		out.Status += "（部分查找）"
	}
	return out, ctx.Err()
}

// A second query reserves its own result limit for the other agents.
func FindOtherSessions(ctx context.Context, phrase, agent string, typed bool) (*SessionHits, error) {
	return findOtherSessions(ctx, phrase, agent, typed, nil, "")
}

// The HTTP index endpoint caps results at 100 before app filtering.
// Reserve space for the entries of other apps sharing the same files.
func indexedSessions(ctx context.Context, phrase, agent, except string, typed bool, limit int) (sessions.SaidFound, error) {
	if off := sessions.OwnOff.Load(); off != nil && (*off)() {
		return sessions.SaidFound{}, nil
	}
	search := sessions.SearchSaid
	if typed {
		search = sessions.SearchSaidTyped
	}
	result, err := search(ctx, sessions.NeedleOf(phrase), agent, except, limit)
	if errors.Is(err, sessions.ErrNoWords) {
		err = nil
	}
	return result, err
}

func findOtherSessions(ctx context.Context, phrase, agent string, typed bool, exclude map[string]bool, app string) (*SessionHits, error) {
	const limit = 20
	result, err := indexedSessions(ctx, phrase, "", agent, typed, limit+len(exclude))
	if err != nil {
		return nil, err
	}
	h := &SessionHits{Phrase: phrase, Matches: make(map[string]sessions.Hit, limit), refs: make(map[string]sessionRef, limit)}
	for _, row := range result.Hits {
		id := stats.SessionID(row.Session.Agent, row.Session.ID)
		if _, ok := h.Matches[id]; ok || id == "" || exclude[id] || row.Session.Agent == agent {
			continue
		}
		if app != "" && clientOf(&row.Session) == parseSessionClient(app) {
			continue
		}
		h.Matches[id] = row.Hit
		h.refs[id] = sessionRef{row.Session.Agent, row.Session.ID}
		h.Ordered = append(h.Ordered, id)
		if len(h.Ordered) == limit {
			break
		}
	}
	h.indexing = result.Listing || result.Indexed < result.Total
	if h.indexing {
		h.retry = time.Now().Add(3 * time.Second)
		h.Status = fmt.Sprintf("已索引 %d / %d", result.Indexed, result.Total)
	} else if result.Cut {
		h.Status = "显示最近匹配的会话"
	}
	return h, nil
}

func (d *Browser) ResetBookNavigation() {
	d.CloseReaderSearch()
	core.DiscardData(&d.BookHits)
	core.DiscardData(&d.OtherHits)
	d.bookNavigation = bookNavigation{}
	d.SessionMenu = core.Collection{}
	if book := d.Books.Data; book != nil {
		book.filter = ConversationFilter{}
		book.maintenance = nil
		book.clearTree()
		book.filtered, book.suggested = nil, nil
	}
}

func (d *Browser) searchBook() {
	d.SearchDue = time.Time{}
	phrase := sessions.NeedleOf(d.Phrase)
	if utf8.RuneCountInString(phrase) < 2 {
		core.DiscardData(&d.BookHits)
		core.DiscardData(&d.OtherHits)
		return
	}
	if d.Books.Busy {
		d.SearchDue = time.Now().Add(150 * time.Millisecond)
		return
	}
	scope := d.Books.Data.searchScope(d.SessionAgent)
	d.searchBody(phrase, false, scope)
	if d.SessionAgent != "" {
		d.searchBody(phrase, true, scope)
	} else {
		core.DiscardData(&d.OtherHits)
	}
}

func (d *Browser) searchBody(phrase string, other bool, scope sessionSearchScope) {
	typed := d.Options.TypedOnly
	target := &d.BookHits
	if other {
		target = &d.OtherHits
	}
	core.LoadData(d.Runtime, target, true, func(ctx context.Context) (*SessionHits, error) {
		return scope.find(ctx, phrase, typed, other)
	})
}

func (d *Browser) EditBookSearch() {
	d.relationOrigin = sessionLocation{}
	d.CloseReaderSearch()
	core.DiscardData(&d.BookHits)
	core.DiscardData(&d.OtherHits)
	if book := d.Books.Data; book != nil {
		book.catalog, book.suggested = nil, nil
	}
	d.LocatedID = ""
	d.SearchDue = time.Time{}
	d.SessionMenu.Lists.ScrollTo(0, ui.Start)
	d.SessionMenu.Revealed = ""
	if utf8.RuneCountInString(sessions.NeedleOf(d.Phrase)) >= 2 {
		d.SearchDue = time.Now().Add(300 * time.Millisecond)
	}
}

func (d *Browser) updateBookSearch(c *ui.Context) {
	if !d.SearchDue.IsZero() {
		if wait := time.Until(d.SearchDue); wait > 0 {
			c.After(wait)
		} else {
			d.searchBook()
		}
		return
	}
	for _, target := range []*core.Dataset[SessionHits]{&d.BookHits, &d.OtherHits} {
		h := target.Data
		if h == nil || h.retry.IsZero() || target.Busy || target.Issue != "" {
			continue
		}
		if wait := time.Until(h.retry); wait > 0 {
			c.After(wait)
		} else {
			d.searchBody(h.Phrase, target == &d.OtherHits, d.Books.Data.searchScope(d.SessionAgent))
		}
	}
}

func (d *Browser) bookFilters(c *ui.Context, book *Conversations, width float32) {
	d.updateBookSearch(c)
	widgets.Row(c, 35).Gap(2).Children(func() {
		field := widgets.Flex(widgets.SearchField(c, "会话全文查找", &d.Phrase, "搜索标题或正文")).Label(i18n.T("会话全文查找"))
		widgets.Tip(c, field, "查找标题、目录、模型、标签或正文   Ctrl + F").OnSubmit(d.searchBook).OnChange(d.EditBookSearch)
		field.OnShortcut(0, ui.KeyDown, func() { d.stepBook(book, 1) })
		field.OnShortcut(0, ui.KeyUp, func() { d.stepBook(book, -1) })
		if d.FocusBookSearch {
			field.Focus()
			d.FocusBookSearch = false
		}
		if d.Phrase != "" {
			widgets.Tip(c, widgets.Action(c, "清空搜索", func() {
				d.Phrase = ""
				d.EditBookSearch()
				d.FocusBookSearch = true
			}).Size(23, 32), "清空搜索   Esc").Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body)
			})
		}
	})
	if d.Phrase != "" || d.Options.TypedOnly {
		ui.Checkbox(c.Key("仅我的输入"), &d.Options.TypedOnly, i18n.T("仅搜索我输入的正文")).OnChange(func() {
			d.Host.SavePreferences()
			d.EditBookSearch()
			d.searchBook()
		})
	}
	widgets.Row(c, 35).Gap(4).Children(func() {
		d.Picker.Field(c, "Agent", d.SessionAgent, widgets.ContextAgentName(widgets.Fallback(d.SessionAgent, "Agent")), false, func() []widgets.Item {
			opts := make([]widgets.Item, 0, len(book.agents))
			for _, agent := range book.agents {
				opts = append(opts, widgets.Item{ID: agent, Name: widgets.ContextAgentName(agent), Note: ""})
			}
			return opts
		}, func(id string) {
			d.SessionAgent = id
			d.SessionMenu = core.Collection{}
			d.EditBookSearch()
			d.searchBook()
		})
		title := "项目"
		if d.sessionFolder != "" {
			title = sessionstats.PlaceName(d.sessionFolder)
		}
		// Reserve space for the longer translated project prompt and its chevron.
		text, _ := c.MeasureText(0, ui.Span{Text: i18n.T("项目"), Font: c.Theme().Font, Size: 13})
		right := min(120, max((width-4)*.5, text+35))
		ui.Row(c).Width(right).AlignItems(ui.Center).Children(func() {
			d.Picker.Field(c, "项目", d.sessionFolder, title, false, func() []widgets.Item {
				opts := make([]widgets.Item, 0, len(book.folders))
				for _, dir := range book.folders {
					opts = append(opts, widgets.Item{ID: dir, Name: sessionstats.PlaceName(dir), Note: dir})
				}
				return opts
			}, func(id string) {
				d.sessionFolder = id
				d.SessionMenu = core.Collection{}
			})
		})
	})
	if d.sessionLabel != "" {
		widgets.Action(c, "清除会话标签", func() {
			d.sessionLabel = ""
			d.SessionMenu = core.Collection{}
		}).FillWidth().Height(28).Gap(6).PaddingX(7).Background(widgets.Soft).Children(func() {
			widgets.Icon(c, "tag", 14, widgets.Body)
			widgets.Flex(widgets.RawLabel(c, d.sessionLabel, 13, widgets.Ink))
			ui.Icon(c, widgets.CloseIcon).Size(13, 13).TextColor(widgets.Body)
		})
	}
	switch {
	case d.BookHits.Busy && d.BookHits.Data == nil:
		widgets.Label(c, "正在查找正文…", 13, widgets.Body)
	case d.BookHits.Issue != "":
		widgets.Tip(c, widgets.Action(c, "重新查找正文", d.searchBook).Height(24), d.BookHits.Issue).Children(func() { widgets.Label(c, "查找失败，点此重试", 13, widgets.Ink) })
	case d.OtherHits.Issue != "":
		widgets.Tip(c, widgets.Action(c, "重查其他 Agent", d.searchBook).Height(24), d.OtherHits.Issue).Children(func() { widgets.Label(c, "其他 Agent 查找失败，重试", 13, widgets.Ink) })
	case d.BookHits.Data != nil && d.BookHits.Data.indexing:
		widgets.Label(c, d.BookHits.Data.Status, 13, widgets.Body)
	case d.OtherHits.Data != nil && d.OtherHits.Data.indexing:
		widgets.Label(c, d.OtherHits.Data.Status, 13, widgets.Body)
	case d.BookHits.Data != nil:
		h := d.BookHits.Data
		visible := d.catalogRows(book, d.BookRows(book))
		label, hint := book.searchSummary(h)
		count := book.bodyHits
		if n := len(visible) - len(book.Grouped) - 1; n > 0 {
			count += n
		}
		widgets.Row(c, 27).Gap(2).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, label, 13, widgets.Body)), hint)
			if count > 1 {
				for _, step := range []struct {
					icon, label, shortcut string
					delta                 int
				}{{"prev", "上个匹配会话", "Ctrl + Shift + F3", -1}, {"next", "下个匹配会话", "Ctrl + F3", 1}} {
					widgets.Tip(c, widgets.Action(c, step.label, func() { d.StepSessionHit(step.delta) }).Size(24, 26).KeepFocus(), step.label+"   "+step.shortcut).Children(func() {
						widgets.Icon(c, step.icon, 14, widgets.Body)
					})
				}
			}
		})
	}
}
