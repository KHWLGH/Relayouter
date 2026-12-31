package stats

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

func testIndex(t *testing.T) *Index {
	t.Helper()
	root := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(key, root)
	}
	target := filepath.Join(root, "magpie")
	if appdir.Config() != target || appdir.Cache() != target || filepath.Dir(settings.Path()) != target || !strings.HasPrefix(usage.Path(), root+string(filepath.Separator)) {
		t.Fatal("Magpie storage outside test directory")
	}
	idx, err := (Cache{dir: root}).Index()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { idx.Close() })
	return idx
}

func allRows(t *testing.T, x *Index, q Query) *Page {
	t.Helper()
	q.Period = usage.All
	p, err := x.Read(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRequestMeasures(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	var rows []usage.Row
	for i := range 7 {
		r := usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i) * time.Minute), Status: 200,
			Provider: "demo", Agent: "codex", Model: "work", Input: 10, Output: 10,
		}, Priced: true, Cost: .125}
		switch i {
		case 0:
			r.CacheRead, r.Reasoning, r.TTFT = 4, 2, 140
		case 1:
			r.CacheWrite, r.Priced, r.Cost = 8, false, 0
		case 2:
			r.CacheUnknown = true
		case 3:
			r.Provider = "kiro"
		case 4:
			r.CacheRead, r.Rejected, r.Status = 12, true, 403
		case 5:
			r.CacheRead, r.Source = 15, "log"
		case 6:
			r.HandedOn, r.CacheRead, r.TTFT = true, 32, 300
		}
		rows = append(rows, r)
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		measure string
		through bool
		count   int
	}{
		{"cache-read", false, 3}, {"cache-read", true, 2}, {"cache-write", false, 1},
		{"cache-miss", false, 1}, {"cache-unknown", false, 2}, {"reasoning", false, 1},
		{"timed", false, 2}, {"unpriced", false, 1},
	} {
		p := allRows(t, x, Query{Measure: tc.measure, Through: tc.through})
		if p.Total != tc.count || len(p.Rows) != tc.count {
			t.Fatalf("%s gateway=%t got %d, want %d", tc.measure, tc.through, p.Total, tc.count)
		}
		spec := p.PlotSpec(false, 0, now)
		plot, err := x.ReadPlot(t.Context(), spec)
		if err != nil || plot.Total.KeyUse != p.Selection {
			t.Fatalf("%s chart used different predicates: %v", tc.measure, err)
		}
	}
}

func TestRequestSearchAndSpeed(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone("")).Add(-time.Minute)
	rows := []usage.Row{
		{Record: usage.Record{Time: now, Agent: "codex", Provider: "relay", Model: "sol", Requested: "fast",
			Served: "luna", Effort: "high", Upstream: "regional", Session: "private-session-72",
			Status: 200, Output: 1000, TTFT: 1500, Millis: 11500}},
		{Record: usage.Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "relay", Model: "sol",
			Status: 200, Output: 1500, TTFT: 500, Millis: 3500}},
		{Record: usage.Record{Time: now.Add(-2 * time.Minute), Agent: "codex", Provider: "relay", Model: "sol",
			Status: 200, Output: 1000, Millis: 30000}, Source: "log"},
		{Record: usage.Record{Time: now.Add(-3 * time.Minute), Agent: "only-mcp", Kind: usage.KindMCP,
			Session: "private-session-73", Requested: "list_notes", Host: "notes"}, Source: usage.SourceMCP},
	}
	if err := x.publish(t.Context(), rows, now.Add(time.Minute), clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"LUNA", "fast", "HIGH", "region", "private-session-72"} {
		p := allRows(t, x, Query{Search: term})
		if p.Total != 1 || p.Rows[0].Served != "luna" {
			t.Fatalf("search %q returned %d matches", term, p.Total)
		}
	}
	for _, term := range []string{"private-session-73", "LIST_NOTES"} {
		p := allRows(t, x, Query{Search: term, Source: usage.SourceMCP})
		if p.Total != 1 || p.Rows[0].Agent != "only-mcp" {
			t.Fatalf("search %q missed an MCP-only agent", term)
		}
	}
	var leaked bool
	if err := x.db.QueryRow("SELECT EXISTS(SELECT 1 FROM facts WHERE instr(search_text, 'private-session'))").Scan(&leaked); err != nil || leaked {
		t.Fatal("raw session ID in search projection", err)
	}
	p := allRows(t, x, Query{MaxTPS: 150})
	if p.Total != 1 || p.Rows[0].TPS <= 0 || p.Rows[0].Served != "luna" {
		t.Fatal("estimated or missing speeds passed the measured speed filter")
	}
	q := Query{Period: usage.All, Search: "relay", MinTTFT: 1500, MaxTPS: p.Rows[0].TPS}
	p = allRows(t, x, q)
	if p.Total != 1 || p.Selection.Tokens != 1000 {
		t.Fatal("combined speed thresholds excluded an exact match")
	}
	plot, err := x.ReadPlot(t.Context(), p.PlotSpec(false, 0, now))
	if err != nil || plot.Total.KeyUse != p.Selection {
		t.Fatal("filtered chart disagrees with list", err)
	}
	path := filepath.Join(t.TempDir(), "slow.csv")
	if n, err := x.SaveCSV(t.Context(), q, path); err != nil || n != 1 {
		t.Fatal("filtered export disagrees with list", n, err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	lines, err := csv.NewReader(file).ReadAll()
	if err != nil || len(lines) != 2 || len(lines[1]) != 20 || lines[1][18] == "" || lines[1][19] != "" {
		t.Fatal("measured output speed missing from CSV", err)
	}
	q.MinTTFT++
	if p := allRows(t, x, q); p.Total != 0 {
		t.Fatal("TTFT threshold reused a stale selection")
	}
}

func TestPublishedUsageSettings(t *testing.T) {
	x := testIndex(t)
	now := time.Now()
	setPrice := 2.5
	for name, change := range map[string]func(*settings.Settings){
		"agent": func(s *settings.Settings) { s.ClientAgents = map[string]string{"relay-usage-tool": "codex"} },
		"price": func(s *settings.Settings) {
			s.ModelPrices = map[string]settings.ModelPrice{"*/alpha": {Input: &setPrice}}
		},
		"like":  func(s *settings.Settings) { s.ModelSameAs = map[string]string{"relay/alpha": "beta"} },
		"alias": func(s *settings.Settings) { s.UsageAliases = map[string]string{"relay/alpha": "beta"} },
	} {
		if err := x.publish(t.Context(), nil, now, clearDigest(), probes{}, nil, nil); err != nil {
			t.Fatal(err)
		}
		p := allRows(t, x, Query{})
		if err := settings.Edit(func(s *settings.Settings) error { change(s); return nil }); err != nil {
			t.Fatal(err)
		}
		if p.Current() {
			t.Errorf("old summary still current after %s changed", name)
		}
		if _, err := x.Read(t.Context(), Query{Period: usage.All}); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("after %s changed, cache returned %v", name, err)
		}
	}
}

func TestLogOrderAtPageBoundary(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	// Oldest to newest in the gateway file, newest first in the ledger.
	request := usage.Record{Time: now, Model: "Alpha", Provider: "test", Status: 200, Input: 12}
	search := usage.Record{Time: now, Model: "Alpha", Provider: "test", Kind: "web_search", Source: usage.SourceSearch, Status: 200}
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	encoder := json.NewEncoder(&logs)
	for _, r := range []usage.Record{search, request, search, request} {
		if err := encoder.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	tail, _ := json.Marshal(search)
	logs.Write(tail)
	if err := os.WriteFile(usage.Path(), []byte(logs.String()), 0600); err != nil {
		t.Fatal(err)
	}
	extra, ok, err := logProbes(t.Context())
	if err != nil || !ok || len(extra) != 2 || extra[0].LogAhead != 1 || extra[1].LogAhead != 2 {
		t.Fatalf("order metadata: %+v %v %v", extra, ok, err)
	}
	rows := make([]usage.Row, PageSize-2)
	for i := range rows {
		rows[i] = usage.Row{Record: request}
		rows[i].Time = now.Add(time.Duration(len(rows)-i) * time.Second)
	}
	rows = append(rows, usage.Row{Record: request}, usage.Row{Record: request})
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{rows: extra}, nil, nil); err != nil {
		t.Fatal(err)
	}
	p := allRows(t, x, Query{})
	if p.Total != PageSize+2 || p.Diagnostic != 2 || p.Sum.Calls != PageSize || p.Sum.Tokens != PageSize*request.Input {
		t.Fatalf("billing or count includes diagnostics: %+v total=%d", p.Sum, p.Total)
	}
	for _, q := range []Query{{}, {Provider: "test", Model: "alpha"}} {
		first := allRows(t, x, q)
		q.Offset = PageSize
		second := allRows(t, x, q)
		if len(first.Rows) != PageSize || len(second.Rows) != 2 || !slices.Equal(first.Rows, p.Rows) {
			t.Fatal("preview, SQL or page boundary mismatch")
		}
		for _, pair := range [][]Request{first.Rows[PageSize-2:], second.Rows} {
			if pair[0].Source != usage.SourceGateway || pair[1].Source != usage.SourceSearch {
				t.Fatal("wrong tie order", pair)
			}
		}
	}
}

func TestFilteredPageOrder(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	rows := make([]usage.Row, 6*PageSize+17)
	var successes []int
	for i := range rows {
		// Ties span page boundaries and both outcomes in the success tab.
		r := usage.Record{Time: now.Add(-time.Duration(i/37) * time.Second), Model: "m", Provider: "p", Status: 200, Input: i + 1}
		switch i % 4 {
		case 0:
			r.Status = 503
		case 1:
			r.Tries = 2
		}
		if r.Status == 200 {
			successes = append(successes, r.Input)
		}
		rows[i] = usage.Row{Record: r}
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	last := (len(successes) - 1) / PageSize * PageSize
	for _, offset := range []int{len(rows), last - PageSize, last - 7, PageSize, 0, last} {
		p := allRows(t, x, Query{Outcome: "success", Offset: offset})
		start := min(offset, last)
		want := successes[start:min(start+PageSize, len(successes))]
		if p.Total != len(successes) || p.Query.Offset != start || len(p.Rows) != len(want) {
			t.Fatalf("offset %d: got %d rows at %d of %d", offset, len(p.Rows), p.Query.Offset, p.Total)
		}
		for i, r := range p.Rows {
			if r.Input != want[i] {
				t.Fatalf("offset %d row %d: got input %d, want %d", offset, i, r.Input, want[i])
			}
		}
	}
}

func TestQuickFilterSelection(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	r := usage.Record{Time: now, Model: "Alpha", Provider: "one", Agent: "demo", Input: 10, Status: 200}
	rows := make([]usage.Row, 5)
	for i := range rows {
		rows[i] = usage.Row{Record: r, Priced: true, Cost: .25}
	}
	rows[1].HandedOn, rows[1].Status = true, 503
	rows[2].Rejected, rows[2].Status = true, 403
	rows[3].Priced = false
	rows[4].Provider, rows[4].Agent, rows[4].Model = "two", "other", "Beta"
	extra := probes{rows: []Request{{At: now, Source: usage.SourceProbe, Provider: r.Provider, Agent: r.Agent, Model: r.Model}}}
	if err := x.publish(t.Context(), rows, now, clearDigest(), extra, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, q := range []Query{{Provider: r.Provider}, {Agent: r.Agent}, {Model: "ALPHA"}} {
		p := allRows(t, x, q)
		if p.Total != 5 || len(p.Rows) != 5 || p.Selection != (KeyUse{Calls: 2, Tokens: 30, Cost: .50}) {
			t.Fatalf("%+v: got %d rows and usage %+v", q, p.Total, p.Selection)
		}
	}
	multi := allRows(t, x, Query{Provider: "one" + usage.PickSep + "two"})
	if multi.Total != 6 || multi.Selection != (KeyUse{Calls: 3, Tokens: 40, Cost: .75}) {
		t.Fatal("multi-select used a single provider's totals")
	}
	filtered := allRows(t, x, Query{Provider: "one", Outcome: "attempt"})
	if filtered.Total != 1 || filtered.Selection != (KeyUse{Tokens: 10, Cost: .25}) {
		t.Fatal("additional filter used the whole provider's totals")
	}
}

func TestSelectionMeasuresAndCSV(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	r := usage.Record{Time: now, Model: "=1+2", Provider: "Gateway", Agent: "Test", RouteID: 47, CallerKeyID: "caller", ProviderKeyID: "upstream", Status: 200, Input: 20, Output: 5, CacheRead: 10, CacheWrite: 5, Masking: 2}
	rows := make([]usage.Row, PageSize+9)
	for i := range rows {
		rows[i] = usage.Row{Record: r, Priced: true, Cost: .25}
		rows[i].Time = now.Add(-time.Duration(i) * time.Second)
	}
	rows[0].Rejected = true
	rows[0].Status = 403
	rows[1].HandedOn = true
	rows[1].Status = 503
	rows[2].Priced = false
	rows[3].Masking = 0
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	q := Query{Period: usage.All, Model: r.Model, Provider: r.Provider, Agent: r.Agent, Route: 47, Masked: true, Caller: SessionID("caller", "caller"), UpstreamKey: SessionID("provider", "upstream"), Since: now.Add(-4 * time.Second).UnixNano(), Before: now.Add(time.Second).UnixNano()}
	p := allRows(t, x, q)
	if p.Total != 4 || p.Selection != (KeyUse{Calls: 2, Tokens: 120, Cost: .50}) {
		t.Fatal(p.Total, p.Selection)
	}
	if p = allRows(t, x, Query{Outcome: "attempt"}); p.Total != 1 || p.Selection.Calls != 0 || p.Selection.Tokens != 40 {
		t.Fatal(p.Total, p.Selection)
	}
	if p = allRows(t, x, Query{Source: "rejected"}); p.Total != 1 || p.Selection != (KeyUse{}) {
		t.Fatal(p.Total, p.Selection)
	}
	path := filepath.Join(t.TempDir(), "export.csv")
	n, err := x.SaveCSV(t.Context(), Query{Period: usage.All, Provider: r.Provider, Offset: PageSize}, path)
	if err != nil || n != len(rows) {
		t.Fatal(n, err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines, err := csv.NewReader(f).ReadAll()
	if err != nil || len(lines) != len(rows)+1 || lines[1][3] != "'=1+2" || lines[len(rows)][0] != rows[len(rows)-1].Time.Format(time.RFC3339Nano) {
		t.Fatal("CSV must include all filtered rows in list order and escape formulas", err)
	}
	if csvText("safe; =x\t-2") != "safe; '=x\t'-2" {
		t.Fatal("unguarded spreadsheet field")
	}
}

func TestSessionPaginationAndScope(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	var rows []usage.Row
	for i := 0; i < 60; i++ {
		id := "s"
		if i > InputPageSize {
			id = fmt.Sprintf("s%d", i)
		}
		rows = append(rows, usage.Row{Record: usage.Record{Time: now.Add(-time.Duration(i) * time.Second), NativeSession: id, Agent: "codex", Provider: "test", Model: "Mixed-Case", Input: 100 + i, Status: 200}})
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	p := allRows(t, x, Query{})
	list, err := x.ActiveSessions(t.Context(), p)
	if err != nil || len(p.Sessions) != 24 || len(list.Rows) != 36 || list.Rows[0].Model != "Mixed-Case" || list.Rows[0].Calls != InputPageSize+1 || list.Rows[0].Tokens != p.Sessions[0].Tokens {
		t.Fatal("truncated or misordered session list", err)
	}
	id := SessionID("codex", "s")
	first, err := x.SessionInputs(t.Context(), p, id, 0)
	if err != nil || !first.More || len(first.Prompts) != InputPageSize || first.Prompts[0].Input != 100 {
		t.Fatal(first, err)
	}
	last, err := x.SessionInputs(t.Context(), p, id, InputPageSize)
	if err != nil || last.More || len(last.Prompts) != 1 || last.Prompts[0].Input != 124 {
		t.Fatal(last, err)
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"codex": false}}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Read(t.Context(), p.Query); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale page", err)
	}
	if _, err := x.SessionInputs(t.Context(), p, id, 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale session", err)
	}
	if _, err := x.SessionCache(t.Context(), p, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale session cache", err)
	}
	if _, err := x.ActiveSessions(t.Context(), p); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale session list", err)
	}
}

func TestHistoryIndexBuildRollback(t *testing.T) {
	x := testIndex(t)
	reader, err := x.cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	now := time.Now().In(usage.Zone(""))
	rows := []usage.Row{{Record: usage.Record{Time: now, Model: "demo", Provider: "test", Input: 7, Status: 200}}}
	publish := func() error { return x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil) }

	// A name collision fails the final CREATE INDEX after facts and the
	// other indexes have been written. The next window must see a clean retry.
	if _, err := x.db.Exec("CREATE TABLE measure_pair(blocker INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil || !strings.Contains(err.Error(), "measure_pair") {
		t.Fatalf("expected index creation to fail, got %v", err)
	}
	var dirty bool
	if err := reader.db.QueryRow(`SELECT (SELECT generation FROM revision) != 0
		OR EXISTS(SELECT 1 FROM facts) OR EXISTS(SELECT 1 FROM daily)
		OR EXISTS(SELECT 1 FROM publication) OR EXISTS(SELECT 1 FROM input_state)
		OR EXISTS(SELECT 1 FROM probe_cache) OR EXISTS(SELECT 1 FROM sqlite_master WHERE name='measure_history')`).Scan(&dirty); err != nil || dirty {
		t.Fatal("partial import after failed index build", err)
	}
	if _, err := x.db.Exec("DROP TABLE measure_pair"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := reader.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Rollback()
	checkEmpty := func() {
		t.Helper()
		var count int
		if err := snapshot.QueryRow("SELECT count(*) FROM facts").Scan(&count); err != nil || count != 0 {
			t.Fatalf("reader saw %d rows in the old snapshot: %v", count, err)
		}
	}
	checkEmpty()
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	checkEmpty()
	if p := allRows(t, reader, Query{Model: "demo", Provider: "test"}); p.Revision != 1 || p.Total != 1 || p.Selection.Tokens != 7 {
		t.Fatal("second window missed the completed import")
	}
}

func TestHistoryIndexUpgradeAndAppend(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	start := usage.Today.Since(now).AddDate(0, 0, -2).Add(time.Hour)
	var rows []usage.Row
	appendRow := func(input int) error {
		r := usage.Record{Time: start.Add(time.Duration(input) * time.Minute), Model: "Alpha", Status: 200, Input: input}
		rows = append([]usage.Row{{Record: r}}, rows...)
		return x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil)
	}
	if err := appendRow(1); err != nil {
		t.Fatal(err)
	}
	// A current publication can still have the previous time index.
	if _, err := x.db.Exec(`DROP INDEX measure_history;
		CREATE INDEX measure_time ON facts(ts DESC,id,tokens,usd,outcome);
		CREATE TRIGGER keep_old BEFORE DELETE ON facts BEGIN SELECT RAISE(ABORT,'rewrote old rows'); END;
		CREATE TRIGGER fail BEFORE INSERT ON facts BEGIN SELECT RAISE(ABORT,'interrupted'); END;`); err != nil {
		t.Fatal(err)
	}
	q := Query{Search: "alpha"}
	before := allRows(t, x, q)
	if err := appendRow(2); err == nil {
		t.Fatal("expected interrupted upgrade")
	}
	if _, err := x.db.Exec("DROP TRIGGER fail"); err != nil {
		t.Fatal(err)
	}
	checkIndex := func(want string) {
		t.Helper()
		var index string
		if err := x.db.QueryRow(`SELECT group_concat(name) FROM pragma_index_list('facts')
			WHERE name IN ('measure_time','measure_history')`).Scan(&index); err != nil || index != want {
			t.Fatalf("time index: got %q, want %q, %v", index, want, err)
		}
	}
	checkIndex("measure_time")
	if p := allRows(t, x, q); p.Revision != before.Revision || p.Total != 1 {
		t.Fatal("failed upgrade changed the publication")
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	checkIndex("measure_history")
	if p := allRows(t, x, q); p.Total != 2 || p.Selection.Tokens != 3 {
		t.Fatal("upgrade missed old or new rows")
	}
	if err := appendRow(3); err != nil {
		t.Fatal(err)
	}
	checkIndex("measure_history")
	if p := allRows(t, x, q); p.Total != 3 || p.Selection.Tokens != 6 || len(p.Rows) != 3 || p.Rows[0].Input != 3 {
		t.Fatal("incremental update after upgrade returned stale search results")
	}
}

func TestUpgradeRollback(t *testing.T) {
	x := testIndex(t)
	now := time.Now()
	rows := []usage.Row{{Record: usage.Record{Time: now, Provider: "test", Model: "m", Status: 200, Input: 22}}}
	publish := func() error { return x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil) }
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	_, err := x.db.Exec(`DROP INDEX measure_pair; DROP INDEX measure_history; DROP INDEX by_failed_try;
        DROP INDEX by_computer;
        ALTER TABLE facts DROP COLUMN search_text;
        ALTER TABLE facts DROP COLUMN computer;
        ALTER TABLE facts DROP COLUMN label_session;
        ALTER TABLE facts DROP COLUMN tokens; ALTER TABLE facts DROP COLUMN usd;
        ALTER TABLE facts DROP COLUMN has_input;
        ALTER TABLE facts DROP COLUMN answer;
        ALTER TABLE facts DROP COLUMN unpriced;
        ALTER TABLE facts DROP COLUMN ttft;
        ALTER TABLE facts DROP COLUMN tps;
        ALTER TABLE facts DROP COLUMN up_bytes;
        ALTER TABLE facts DROP COLUMN down_bytes;
        CREATE INDEX by_time ON facts(ts DESC,id);
        CREATE TRIGGER fail BEFORE INSERT ON facts BEGIN SELECT RAISE(ABORT,'test'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil {
		t.Fatal("upgrade bypassed row migration")
	}
	var migrated bool
	err = x.db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name IN ('tokens','tps','answer','computer','label_session','search_text'))").Scan(&migrated)
	if err != nil || migrated {
		t.Fatal("failed upgrade changed the schema", err)
	}
	if _, err := x.db.Exec("DROP TRIGGER fail"); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	if p := allRows(t, x, Query{Provider: "test"}); p.Selection.Tokens != 22 || p.Total != 1 {
		t.Fatal("old day's measures were not restored")
	}
	var answer string
	if err := x.db.QueryRow("SELECT answer FROM facts WHERE ttft=0 AND tps=0 AND up_bytes=0 AND down_bytes=0 AND unpriced=1").Scan(&answer); err != nil || answer != "m" {
		t.Fatal("missing metrics after migration", answer, err)
	}
}

func TestWatch(t *testing.T) {
	x := testIndex(t)
	path := filepath.Join(x.cache.dir, "usage-test")
	now := time.Now()
	w := Watch{Until: now.Add(time.Minute).UnixNano(), Clears: clearDigest(), Sources: []SourceFile{fileState(path)}}
	if changed, invalid := w.Check(now); changed || invalid {
		t.Fatal("idle files should not start an update")
	}
	if err := os.WriteFile(path, []byte("new record"), 0600); err != nil {
		t.Fatal(err)
	}
	if changed, invalid := w.Check(now); !changed || invalid {
		t.Fatal("append should keep the old preview visible")
	}
	if changed, invalid := w.Check(now.Add(time.Minute)); !changed || !invalid {
		t.Fatal("day boundary should discard old period")
	}
	w.Clears[0] ^= 1
	if changed, invalid := w.Check(now); !changed || !invalid {
		t.Fatal("changed scope should discard old data")
	}
}
