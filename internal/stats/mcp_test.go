package stats

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestMCPToolsAndDrillDown(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone("")).Truncate(time.Second)
	end := now.Add(-time.Hour)
	start := end.Add(-72 * time.Hour)
	project := newProjector()
	var extra []Request
	add := func(at time.Time, server, tool, failure string) {
		r := usage.Record{
			Time: at, Source: usage.SourceMCP, Kind: usage.KindMCP, Host: server, Requested: tool,
			Error: failure, Agent: "demo", Provider: "example", Model: "Model", CallerKeyID: "caller",
			Millis: 53, Masking: 1, ProviderAccount: "private-account", ProviderKeyName: "private-label",
			ProviderKeyID: "private-id", Session: "private-session", ErrType: "private-error",
			Upstream: "private-target", Endpoint: "/private-path?token=private-value",
		}
		extra = append(extra, project.request(usage.Row{Record: r}))
	}
	add(end, "alpha", "Read", "")
	add(end.Add(-time.Minute), "beta", "Read", "private-body")
	add(end.Add(-2*time.Minute), "alpha", "-list", "")
	add(end.Add(-3*time.Minute), "beta", "read", "")
	for i := range PageSize + 2 {
		add(end.Add(-time.Duration(i+4)*time.Minute), "alpha", "Read", "")
	}
	add(start, "alpha as private-account", "Read", "private-body")
	add(start.Add(-time.Nanosecond), "alpha", "Read", "")
	ordinary := usage.Row{Record: usage.Record{Time: start, Model: "Model", Provider: "example", Input: 30, Status: 200}}
	if err := x.publish(t.Context(), []usage.Row{ordinary}, now, clearDigest(), probes{rows: extra}, nil, nil); err != nil {
		t.Fatal(err)
	}
	all := allRows(t, x, Query{})
	if len(all.Tools) != 0 || all.Total != len(extra)+1 || all.Sum.Calls != 1 || all.Sum.Tokens != 30 {
		t.Fatal("MCP calls changed model totals or populated the ordinary view")
	}
	q := Query{Period: usage.All, Purpose: usage.PurposeOf(usage.KindMCP), Since: start.UnixNano(), Before: end.UnixNano()}
	const calls = PageSize + 3
	p := allRows(t, x, q)
	if p.Total != calls+3 || len(p.Rows) != PageSize || p.Selection != (KeyUse{}) || len(p.Tools) != 4 || p.ToolFailures != 2 {
		t.Fatal("MCP tally did not cover the entire filtered period")
	}
	top := p.Tools[0]
	if top.Server != "alpha" || top.Tool != "Read" || top.Calls != calls || top.Failed != 1 ||
		!top.Last.Equal(end.Add(-4*time.Minute)) || top.PerDay != float64(calls)/3 {
		t.Fatal("incorrect first, last, daily rate or error count")
	}
	if p.Tools[1].Tool != "-list" || p.Tools[2].Server != "beta" || p.Tools[2].Tool != "Read" || p.Tools[3].Tool != "read" {
		t.Fatal("tool identity or stable tie order lost")
	}
	q.Offset = PageSize
	next := allRows(t, x, q)
	if !slices.Equal(next.Tools, p.Tools) || next.ToolFailures != 2 || len(next.Rows) != p.Total-PageSize {
		t.Fatal("paging changed the tool summary")
	}
	scope := q
	scope.Source, scope.Purpose, scope.Search = usage.SourceMCP, "", "ALPHA"
	scope.Agent, scope.Provider, scope.Model, scope.Masked = "demo", "example", "model", true
	scope.Account, scope.Caller = AccountID("example", "private-account"), SessionID("caller", "caller")
	scope.Rank = RankPick{By: "agent", ID: "demo"}
	restored := allRows(t, x, scope)
	if restored.Total != calls+1 || len(restored.Tools) != 2 {
		t.Fatal("source, search or existing filters did not carry through to the summary")
	}
	first := scope
	first.Offset = 0
	if page := allRows(t, x, first); len(page.Tools) != 2 || &page.Tools[0] != &restored.Tools[0] || len(page.Rows) != PageSize {
		t.Fatal("returning from a restored later page should reuse the tool tally and load the first rows")
	}
	scope.Search, scope.MCPServer, scope.MCPTool, scope.Outcome = "READ", "alpha", "Read", "failed"
	if page := allRows(t, x, scope); page.Total != 1 || page.ToolFailures != 1 || len(page.Tools) != 1 ||
		page.Rows[0].Status != "失败" || !page.Rows[0].At.Equal(start) || page.Query.Offset != 0 {
		t.Fatal("failure drill-down did not select the original tool")
	}
	scope.Pick = Span{From: end.UnixNano(), Until: end.Add(time.Second).UnixNano()}
	scope.Outcome = "success"
	if page := allRows(t, x, scope); page.Total != 1 || page.Tools[0].PerDay != 1 || !page.Tools[0].Last.Equal(end) {
		t.Fatal("chart pick did not replace the period")
	}
	scope.Through = true
	if page := allRows(t, x, scope); page.Total != 0 || len(page.Tools) != 0 {
		t.Fatal("MCP calls counted as through requests")
	}
	for _, tab := range []struct {
		name  string
		save  func(string) (int, error)
		count int
	}{
		{"requests", func(path string) (int, error) { return x.SaveCSV(t.Context(), q, path) }, p.Total},
		{"tools", func(path string) (int, error) { return x.SaveMCPCSV(t.Context(), q, path) }, len(p.Tools)},
	} {
		path := filepath.Join(t.TempDir(), tab.name+".csv")
		n, err := tab.save(path)
		if err != nil || n != tab.count {
			t.Fatalf("incomplete %s export: %d rows, %v", tab.name, n, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte("private-")) || !bytes.Contains(data, []byte("'-list")) {
			t.Fatal("unsafe or incomplete MCP export")
		}
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil || len(rows) != n+1 {
			t.Fatal("malformed export")
		}
		if tab.name == "tools" {
			if rows[1][0] != "alpha" || rows[1][1] != "Read" || rows[1][4] != "1" || rows[1][5] == "" {
				t.Fatal("incorrect tool summary columns")
			}
		} else if rows[1][16] != "beta" || rows[1][17] != "Read" {
			t.Fatal("request export missing MCP fields")
		}
	}
	for _, query := range []string{
		"SELECT count(*) FROM facts WHERE instr(detail, 'private-')>0",
		"SELECT count(*) FROM publication WHERE instr(page, 'private-')>0",
		"SELECT count(*) FROM probe_cache WHERE instr(details, 'private-')>0",
		"SELECT count(*) FROM daily WHERE instr(sums, 'private-')>0",
	} {
		var leaked int
		if err := x.db.QueryRow(query).Scan(&leaked); err != nil || leaked != 0 {
			t.Fatal("private data reached the local index")
		}
	}
}

func TestMCPUpgradeAndMissingNames(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	var log bytes.Buffer
	enc := json.NewEncoder(&log)
	for i, server := range []string{"", "magpie", "https://private-user:private-password@host/path"} {
		r := usage.Record{Time: now.Add(-time.Duration(i) * time.Second), Source: usage.SourceMCP, Kind: usage.KindMCP, Host: server}
		if i == 2 {
			r.Requested = `{"private-argument":1}`
		}
		if err := enc.Encode(r); err != nil {
			t.Fatal("could not encode fixture")
		}
	}
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usage.Path(), log.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := x.Refresh(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	// Simulate a previous publication whose probe cache discarded Host.
	if _, err := x.db.Exec(`DROP INDEX by_mcp;
		DROP INDEX measure_history;
		ALTER TABLE facts DROP COLUMN mcp_server;
		ALTER TABLE facts DROP COLUMN mcp_tool;
		UPDATE revision SET generation=generation+1;
		UPDATE publication SET page=json_set(page,'$.Version',?);
		UPDATE probe_cache SET details='[]',stamp=X'00';`, projectionVersion-1); err != nil {
		t.Fatal(err)
	}
	q := Query{Period: usage.All, Purpose: usage.PurposeOf(usage.KindMCP)}
	if _, err := x.Read(t.Context(), q); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("old projection was served without rebuilding")
	}
	if err := x.Refresh(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	p := allRows(t, x, q)
	if len(p.Tools) != 3 || p.Tools[0].Server != "" || p.Tools[1].Server != "magpie" {
		t.Fatal("missing server was merged with a named server or old cache reused")
	}
	data, err := json.Marshal(p)
	if err != nil || bytes.Contains(data, []byte("private-")) {
		t.Fatal("unsafe identifier stored in the projection")
	}
	q.MCPServer, q.MCPTool = UnnamedMCP, UnnamedMCP
	if p := allRows(t, x, q); p.Total != 1 || len(p.Tools) != 1 || p.Tools[0].Tool != "" {
		t.Fatal("missing names cannot be selected independently")
	}
}

func TestMCPPrivateNames(t *testing.T) {
	testenv.IsolateAccounts(t)
	record := usage.Record{ProviderAccount: "private-account", CallerKeyName: "private-key-label"}
	for _, name := range []string{
		record.ProviderAccount, record.CallerKeyName, "private-user@example.invalid",
		"sk-" + strings.Repeat("A7cdF9gK", 5), "https://example.invalid/mcp?token=private",
		`{"arguments":{"prompt":"private"}}`,
	} {
		if got := mcpName(name, &record); got == "" || strings.Contains(got, name) || !strings.HasPrefix(got, "已隐藏-") {
			t.Fatal("a private MCP identifier reached display or export")
		}
	}
}
