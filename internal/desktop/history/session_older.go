package history

import (
	"context"
	"fmt"
	"slices"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// The command palette takes the same immutable search snapshot as the
// session sidebar. The returned function runs on the search worker.
func (book *Conversations) CatalogSearch() func(context.Context, string, bool) (*SessionHits, error) {
	scope := book.searchScope("")
	return func(ctx context.Context, phrase string, typed bool) (*SessionHits, error) {
		return scope.find(ctx, phrase, typed, false)
	}
}

type olderMatches struct {
	source *Conversations
	rows   []sessions.Session
}

// A search hit names the file agent, not necessarily the displayed app.
// Manage assembles just the requested rows in one pass, including their
// current app, price, and parent information. Never scan once per hit.
func (scope sessionSearchScope) collectOlder(ctx context.Context, h *SessionHits, other bool) error {
	need := make(map[sessionRef]string)
	for id, ref := range h.refs {
		if !scope.known[id] {
			need[ref] = id
		}
	}
	if len(need) == 0 {
		return ctx.Err()
	}
	rows, err := olderSessions(ctx, need)
	if err != nil {
		return err
	}
	kept := rows[:0]
	for _, s := range rows {
		ref := sessionRef{s.Agent, s.ID}
		id, ok := need[ref]
		if !ok {
			continue
		}
		delete(need, ref)
		if scope.app != "" && (widgets.Fallback(s.App, s.Agent) == scope.app) == other {
			delete(h.Matches, id)
			continue
		}
		kept = append(kept, s)
	}
	// The index and the session list can change independently, for example
	// if an agent removes a conversation while its search is running.
	for _, id := range need {
		delete(h.Matches, id)
		h.missing++
	}
	if len(kept) != 0 {
		h.pending = &olderMatches{scope.book, slices.Clip(kept)}
	}
	h.Ordered = slices.DeleteFunc(h.Ordered, func(id string) bool { _, ok := h.Matches[id]; return !ok })
	return ctx.Err()
}

func olderSessions(ctx context.Context, need map[sessionRef]string) ([]sessions.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var local []sessions.Session
	if off := sessions.OwnOff.Load(); off == nil || !(*off)() {
		view := sessions.Manage(sessions.ManageAsk{
			Pick: func([]sessions.AgentCount) string { return sessions.EveryAgent },
			Page: func(rows sessions.ManagedRows) []int {
				var page []int
				for i := range rows.Len() {
					if ctx.Err() != nil {
						return nil
					}
					if _, ok := need[sessionRef{rows.Agent(i), rows.ID(i)}]; ok {
						page = append(page, i)
					}
				}
				return page
			},
		})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, row := range view.Sessions {
			local = append(local, row.Session)
		}
		usage.ClaudeSides(local)
	}
	if len(local) == len(need) {
		return local, ctx.Err()
	}

	// Match GatewayBeside's eligibility checks and prefer native files.
	all, hidden, title := usage.EveryGatewaySession(), sessions.GatewayHidden(), sessions.GatewayTitler()
	var external []sessions.ExternalSession
	for ref := range need {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if i := all.Find(ref.agent, ref.id); i >= 0 {
			g := all.At(i)
			if !g.SpentNothing() && !hidden(g.Agent, g.ID, g.Last) {
				row := g.External()
				row.Title = title(g.Agent, g.ID)
				external = append(external, row)
			}
		}
	}
	return sessions.MergeExternal(local, external), ctx.Err()
}

// IncludeSearchHits runs on the UI thread. An answer can only extend the
// catalog it was requested for, never a newly refreshed permission scope.
func (book *Conversations) IncludeSearchHits(h *SessionHits) {
	if h == nil || h.pending == nil {
		return
	}
	p := h.pending
	h.pending = nil
	if book == nil || book != p.source {
		return
	}
	add := p.rows[:0]
	for _, s := range p.rows {
		if book.ResolveID(stats.SessionID(s.Agent, s.ID)) == "" {
			add = append(add, s)
		}
	}
	if len(add) == 0 {
		return
	}
	start := len(book.Items)
	_ = book.addRows(context.Background(), add)
	if book.older == nil {
		book.older = make(map[string]bool)
	}
	for _, row := range book.Items[start:] {
		book.older[row.ID] = true
	}
	slices.SortStableFunc(book.Items, func(a, b widgets.Item) int {
		return book.ByID[b.ID].Last.Compare(book.ByID[a.ID].Last)
	})
	book.filter, book.filtered = ConversationFilter{}, nil
	book.maintenance, book.relations = nil, nil
	book.selectionChecked = false
	book.clearTree()
}

func (book *Conversations) searchSummary(h *SessionHits) (string, string) {
	label := fmt.Sprintf("正文匹配 %d 个会话", book.bodyHits)
	hint := label
	if book.olderHits > 0 {
		label = fmt.Sprintf("正文 %d · 较早 %d", book.bodyHits, book.olderHits)
		hint += fmt.Sprintf("，其中 %d 个来自较早的历史记录，已按搜索结果补入目录。", book.olderHits)
	}
	if h.partial {
		label = fmt.Sprintf("部分匹配 %d", book.bodyHits)
		hint += "\n" + h.Status
	}
	if h.missing > 0 {
		label = fmt.Sprintf("匹配 %d · 失效 %d", book.bodyHits, h.missing)
		hint += fmt.Sprintf("\n另有 %d 条索引记录已不可用，可刷新会话列表后重试。", h.missing)
	}
	return label, hint
}
