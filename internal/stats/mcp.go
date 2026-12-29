package stats

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/usage"
)

// Empty filter values mean all. A missing server or tool is still a
// distinct group, even alongside a server literally named "magpie".
const UnnamedMCP = "\x00"

func (q Query) PicksMCP() bool {
	return q.Purpose == usage.PurposeOf(usage.KindMCP) || q.Source == usage.SourceMCP || q.MCPServer != "" || q.MCPTool != ""
}

// Tool names come from the caller. Keep identifiers, never a URL, an
// account, a credential or a serialized argument used in place of a name.
// Opaque fallbacks still allow distinct calls to be filtered separately.
func mcpName(name string, r *usage.Record) string {
	if name == "" {
		return ""
	}
	identifier := len(name) <= 256 && !strings.Contains(name, "://") && !strings.HasPrefix(name, "/")
	for _, ch := range name {
		if !unicode.IsLetter(ch) && !unicode.IsNumber(ch) && !unicode.IsMark(ch) && !strings.ContainsRune("._-:/", ch) {
			identifier = false
			break
		}
	}
	if !identifier || strings.EqualFold(name, r.Account()) || name == r.CallerKeyName || name == r.ProviderKeyName ||
		name == r.CallerKeyID || name == r.ProviderKeyID || redact.Scrub(name) != name {
		return "已隐藏-" + SessionID("mcp", name)
	}
	return name
}

// Host and Requested have different meanings on this lane. Magpie marks
// failures by Error alone. Neither that text nor the endpoint is needed.
func (p *rowProjector) mcpRequest(r *usage.Row, session, label string) Request {
	server, _, _ := strings.Cut(r.Host, " as ")
	status := "成功"
	if r.Error != "" {
		status = "失败"
	}
	return Request{
		Source: usage.SourceMCP, Kind: usage.KindMCP, At: r.Time.Local(), Duration: r.Millis,
		MCPServer: mcpName(server, &r.Record), Requested: mcpName(r.Requested, &r.Record),
		Status: status, FailedTry: r.Error != "", Model: r.Model, Provider: r.Provider, Agent: r.Agent,
		Session: session, LabelSession: label, Remote: r.Computer != "", Computer: p.opaque("computer", r.Computer),
		Account: p.account(r.Provider, r.Account()), Caller: p.opaque("caller", r.CallerKeyID),
		UpstreamKey: p.opaque("provider", r.ProviderKeyID), Route: r.RouteID, Masking: r.Masking,
	}
}

// A chart selection replaces the period. Otherwise Before narrows it.
// A single reporting day counts as one even at a daylight-saving change.
func (p *Page) mcpEnd(now time.Time) (end time.Time, day bool) {
	q := p.Query
	from, until := p.From, p.Until
	if q.Pick.Active() {
		from, until = q.Pick.From, q.Pick.Until
	} else {
		if q.Since != 0 && (from == 0 || q.Since > from) {
			from = q.Since
		}
		if q.Before != 0 && (until == 0 || q.Before < until) {
			until = q.Before
		}
	}
	if until == 0 {
		return now, false
	}
	end = time.Unix(0, until)
	day = from != 0 && time.Unix(0, from).In(now.Location()).AddDate(0, 0, 1).Equal(end)
	if end.After(now) {
		end = now
	}
	return end, day
}

// Group the whole selection before paging in the same read transaction
// as its rows. No request details are decoded for the tally.
func (p *Page) readMCPTools(ctx context.Context, tx *sql.Tx, where string, args []any) error {
	rows, err := tx.QueryContext(ctx, `SELECT mcp_server,mcp_tool,count(*),sum(failed_try),min(ts),max(ts)
		FROM facts`+where+` GROUP BY mcp_server,mcp_tool ORDER BY count(*) DESC,mcp_server,mcp_tool`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.Total, p.Selection = 0, KeyUse{}
	p.toolsAt = time.Now().In(usage.Zone(""))
	end, day := p.mcpEnd(p.toolsAt)
	for rows.Next() {
		var t usage.ToolCalls
		var first, last int64
		if err := rows.Scan(&t.Server, &t.Tool, &t.Calls, &t.Failed, &first, &last); err != nil {
			return err
		}
		t.Last = time.Unix(0, last)
		days := 1.0
		if !day {
			days = max(days, end.Sub(time.Unix(0, first)).Hours()/24)
		}
		t.PerDay = float64(t.Calls) / days
		p.Tools = append(p.Tools, t)
		p.Total += t.Calls
		p.ToolFailures += t.Failed
	}
	return rows.Err()
}
