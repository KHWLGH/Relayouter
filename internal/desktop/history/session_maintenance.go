package history

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type sessionMaintenance struct {
	moves []CodexChange
	empty []sessions.Session
}

// List omits empty files. Ask the management reader to assemble only
// missing files and Codex rows, whose providers are management metadata.
func (book *Conversations) discoverMaintenance(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	view := sessions.Manage(sessions.ManageAsk{
		Pick: func([]sessions.AgentCount) string { return sessions.EveryAgent },
		Page: func(rows sessions.ManagedRows) []int {
			var page []int
			for i := range rows.Len() {
				if ctx.Err() != nil {
					return nil
				}
				agent := rows.Agent(i)
				if agent == "codex" || book.ResolveID(stats.SessionID(agent, rows.ID(i))) == "" {
					page = append(page, i)
				}
			}
			return page
		},
	})
	now := time.Now()
	for _, row := range view.Sessions {
		id := stats.SessionID(row.Agent, row.ID)
		if s, ok := book.ByID[id]; ok && needsCodexMove(row) && s.Path == row.Path {
			if book.moves == nil {
				book.moves = make(map[string]CodexChange)
			}
			book.moves[id] = codexChange(row)
		} else if emptyCandidate(row, now) && book.ResolveID(id) == "" {
			book.empty = append(book.empty, row.Session)
		}
	}
}

// Reuse the catalog filter, including folded projects. Body suggestions
// under other apps must never be preselected for a move.
func (book *Conversations) maintenanceFor(rows []widgets.Item) *sessionMaintenance {
	if book.maintenance != nil {
		return book.maintenance
	}
	picks := &sessionMaintenance{}
	if len(book.moves) > 0 {
		for _, item := range rows {
			if move, ok := book.moves[item.ID]; ok {
				picks.moves = append(picks.moves, move)
			}
		}
	}
	f := book.filter
	if f.Search == "" && f.Label == "" {
		for _, s := range book.empty {
			if f.Agent != "" && f.Agent != widgets.Fallback(s.App, s.Agent) || f.Folder != "" && f.Folder != s.Cwd {
				continue
			}
			picks.empty = append(picks.empty, s)
		}
	}
	book.maintenance = picks
	return picks
}

func (d *Browser) maintenanceActions(c *ui.Context, picks *sessionMaintenance) {
	if len(picks.moves)+len(picks.empty) == 0 {
		return
	}
	busy := d.Saving || d.SessionWorking || d.Books.Busy
	widgets.Row(c, 28).Gap(5).Children(func() {
		if n := len(picks.moves); n > 0 {
			tip := fmt.Sprintf("%d 个 Codex 主会话来自其他供应商，在当前历史中隐藏。查看并选择迁移。", n)
			widgets.Tip(c, widgets.Flex(widgets.Action(c, "迁移隐藏的 Codex 会话", func() {
				d.Host.PromptSheet(d.CodexMoveSheet(picks.moves, false))
			})).Height(28).Disabled(busy), tip).Children(func() {
				widgets.Label(c, "迁移 Codex "+widgets.Number(n), 13, widgets.Ink)
			})
		}
		if n := len(picks.empty); n > 0 {
			tip := fmt.Sprintf("检查 %d 个可能为空的会话，确认后移入回收站", n)
			widgets.Tip(c, widgets.Flex(widgets.Action(c, "清理空会话", func() {
				d.planEmptyCleanup(picks.empty)
			})).Height(28).Disabled(busy), tip).Children(func() {
				widgets.Label(c, "空会话 "+widgets.Number(n), 13, widgets.Ink)
			})
		}
	})
}
