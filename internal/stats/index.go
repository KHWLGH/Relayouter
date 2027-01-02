package stats

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	_ "modernc.org/sqlite"
)

// Choose larger pages before enabling WAL to reduce I/O on bulk writes and
// index scans. Existing databases keep the page size in their file header.
const schema = `
PRAGMA page_size=32768;
PRAGMA journal_mode=WAL;
CREATE TABLE IF NOT EXISTS revision(id INTEGER PRIMARY KEY, generation INTEGER NOT NULL);
INSERT OR IGNORE INTO revision VALUES(1,0);
CREATE TABLE IF NOT EXISTS publication(period TEXT PRIMARY KEY, page BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS input_state(id INTEGER PRIMARY KEY, stamp BLOB);
CREATE TABLE IF NOT EXISTS append_state(id INTEGER PRIMARY KEY, generation INTEGER, background BLOB, off INTEGER, hash TEXT);
CREATE TABLE IF NOT EXISTS append_summary(period TEXT PRIMARY KEY, data BLOB, digest BLOB);
CREATE TABLE IF NOT EXISTS probe_cache(id INTEGER PRIMARY KEY, stamp BLOB, details BLOB);
CREATE TABLE IF NOT EXISTS daily(day TEXT PRIMARY KEY, digest BLOB NOT NULL, sums BLOB);
CREATE TABLE IF NOT EXISTS facts(
    id INTEGER PRIMARY KEY, day TEXT NOT NULL, ts INTEGER NOT NULL,
    model TEXT, provider TEXT, agent TEXT, source TEXT, outcome TEXT,
    session TEXT, caller TEXT, upstream_key TEXT, route_id INTEGER, purpose TEXT, masked INTEGER, detail BLOB NOT NULL,
    tokens INTEGER, usd REAL, has_input INTEGER, account TEXT, remote INTEGER, failed_try INTEGER,
    answer TEXT, unpriced INTEGER, ttft INTEGER, tps REAL, up_bytes INTEGER, down_bytes INTEGER,
    cache_read INTEGER, cache_write INTEGER, cache_known INTEGER, reasoning INTEGER,
    computer TEXT, label_session TEXT, mcp_server TEXT, mcp_tool TEXT, search_text TEXT
);
CREATE INDEX IF NOT EXISTS by_day ON facts(day);
CREATE INDEX IF NOT EXISTS by_caller ON facts(caller,ts DESC,id) WHERE caller!='';
CREATE INDEX IF NOT EXISTS by_upstream_key ON facts(upstream_key,ts DESC,id) WHERE upstream_key!='';
`

type Index struct {
	db         *sql.DB
	cache      Cache
	mu         sync.Mutex
	generation int64
	pages      map[Query]*Page
	plots      plotCache
}

func (c Cache) Index() (*Index, error) {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return nil, err
	}
	// Keep roughly 128 of the larger pages per connection on demand.
	// Negative cache_size is in KiB, including when opening older files.
	db, err := sql.Open("sqlite", filepath.Join(c.dir, "usage-v3.sqlite")+"?_pragma=busy_timeout(3000)&_pragma=cache_size(-4096)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	// The desktop may sit in the tray for hours after a large search.
	// Retire idle SQLite connections and their page caches, never interrupt
	// an active read or the publisher.
	db.SetConnMaxIdleTime(time.Minute)
	if _, err = db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Index{db: db, cache: c}, nil
}
func (x *Index) Close() error { return x.db.Close() }

// ReleaseHistoryCache drops speculative history data after an extended
// hide. The current view owns its immutable page and plot independently.
// Keep preset summaries for the tray and for the next read on restore.
func (x *Index) ReleaseHistoryCache() {
	x.mu.Lock()
	defer x.mu.Unlock()
	for q := range x.pages {
		if !q.Overview() || q.Period.IsRange() || q.Period.Last() > 0 {
			delete(x.pages, q)
		}
	}
	x.plots = plotCache{}
}

func clearDigest() [32]byte {
	s := settings.Ref()
	data, _ := json.Marshal(struct {
		Clears       []settings.UsageClear
		Reads        *settings.SessionReads
		Zone         string
		DayStart     int
		ClientAgents map[string]string              `json:",omitempty"`
		ModelPrices  map[string]settings.ModelPrice `json:",omitempty"`
		ModelSameAs  map[string]string              `json:",omitempty"`
		UsageAliases map[string]string              `json:",omitempty"`
	}{settings.UsageClearedNow(), s.SessionReads, s.TimeZone, s.DayStart, s.ClientAgents, s.ModelPrices, s.ModelSameAs, s.UsageAliases})
	return sha256.Sum256(data)
}

var (
	ErrIndexBusy    = errors.New("另一个窗口正在更新用量")
	ErrScopeChanged = errors.New("统计范围已变更")
	ErrLedgerRead   = errors.New("无法读取网关日志")
)

// Refresh runs in the index process. Serialize the entire read, not only
// the SQLite commit: a slower reader must never overwrite a newer source.
func (x *Index) Refresh(ctx context.Context, force bool, report func(Update)) error {
	unlock, held := filelock.Lock(filepath.Join(x.cache.dir, "publish.lock"), 2*time.Minute)
	if !held {
		return ErrIndexBusy
	}
	defer unlock()
	if err := x.cache.UpdatePrices(); err != nil {
		return err
	}
	before := clearDigest()
	now := time.Now().In(usage.Zone(""))
	// The source stamp and the actual ledger must see one listing,
	// especially when a new agent file appears during a cold import.
	defer sessions.OneListing()()
	state, err := sourceFingerprint(ctx, now.Location())
	if err != nil {
		return err
	}
	if report != nil {
		report(Update{Watch: watchSources(x.cache, now, before, state.listing), Stage: fmt.Sprintf("正在核对网关日志和 %d 个会话来源", len(state.listing.Sources))})
	}
	_, readErr := x.Read(ctx, Query{Period: usage.Today})
	var stamp []byte
	if !force && readErr == nil {
		var unchanged bool
		stamp, unchanged, err = x.inputs(ctx, state, before)
		if err != nil {
			return err
		}
		if !unchanged && state.hasLog && gatewayTail != nil {
			ok, err := x.appendLog(ctx, state, now, before, stamp, report)
			if ok || err != nil {
				return err
			}
		}
		if unchanged {
			// An index-only upgrade must also reach inactive ledgers. It
			// changes neither the published rows nor their revision.
			tx, err := x.db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := ensureHistoryMeasure(ctx, tx); err != nil {
				return err
			}
			return tx.Commit()
		}
	}
	var history []*sessions.CallSource
	if errors.Is(readErr, sql.ErrNoRows) {
		files := state.listing.Sources
		if report != nil {
			files, history = previewSources(files, now)
		}
		x.cache.seedCalls(ctx, files, report)
	}
	extra, err := x.diagnostics(ctx, state, now.Location())
	if err != nil {
		return err
	}
	if len(history) > 0 {
		// A first import may need to parse years of old sessions. Publish
		// only a transient current-day view until the full join commits.
		if err := previewToday(ctx, now, before, extra.rows, report); err != nil {
			return err
		}
		x.cache.seedCalls(ctx, history, nil)
	}
	if stamp == nil {
		stamp, err = state.callStamp(ctx)
		if err != nil {
			return err
		}
	}
	if before != clearDigest() {
		return ErrScopeChanged
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ledger := readLedger(now)
	if fault := usage.LogUnread(); fault != nil {
		return fmt.Errorf("%w: %w", ErrLedgerRead, fault)
	}
	if report != nil {
		report(Update{Stage: fmt.Sprintf("正在汇总 %d 条用量记录", len(ledger.Rows))})
	}
	if readErr == nil {
		report = nil
	}
	if logPosition != nil {
		extra.background = state.background
	}
	return x.publish(ctx, ledger.Rows, now, before, extra, stamp, report)
}

// Resolve repeated model aliases against the same catalog while reading
// one ledger. Release both holds before rechecking session permissions.
func readLedger(now time.Time) usage.Ledgered {
	return readPeriod(usage.All, now)
}

func readPeriod(period usage.Period, now time.Time) usage.Ledgered {
	defer filememo.Hold()()
	defer provider.Hold()()
	return usage.LedgerOfAt(period, usage.Filter{Zone: now.Location()}, now)
}

func previewToday(ctx context.Context, now time.Time, clears [32]byte, extra []Request, report func(Update)) error {
	s := newSnapshot(usage.Today, now)
	// Include yesterday for the comparison line, in the same zone and
	// calendar days as the final summary (including DST transitions).
	period, ok := usage.RangeOf(s.start.AddDate(0, 0, -1).Format(time.DateOnly), now.Format(time.DateOnly))
	if !ok {
		return nil
	}
	ledger := readPeriod(period, now)
	if fault := usage.LogUnread(); fault != nil {
		return fmt.Errorf("%w: %w", ErrLedgerRead, fault)
	}
	project := newProjector()
	for i := range ledger.Rows {
		if ledger.Rows[i].Time.Before(s.start) {
			break
		}
		if i%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		r := project.request(ledger.Rows[i])
		s.add(&r, groupOf(&r))
	}
	p := s.finish()
	p.Clears = clears
	p.compare(ledger.Rows, now)
	p.includeProbes(extra)
	if ctx.Err() == nil && p.Current() {
		report(Update{Page: p, Stage: "今日预览，正在读取历史用量"})
	}
	return ctx.Err()
}

// Claim the writer before comparing day digests. A changed, moved or
// deleted request invalidates its entire day, including equal timestamps.
// WAL readers see either the old publication or the complete replacement.
func (x *Index) publish(ctx context.Context, rows []usage.Row, now time.Time, clears [32]byte, extra probes, stamp []byte, preview func(Update)) error {
	descending := func(a, b usage.Row) int { return b.Time.Compare(a.Time) }
	if !slices.IsSortedFunc(rows, descending) {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, descending)
	}
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE revision SET generation=generation+1 WHERE id=1"); err != nil {
		return err
	}
	if err = ensureMeasures(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM publication"); err != nil {
		return err
	}
	project := newProjector()
	// A calendar selection can extend beyond the selected period. Include
	// every session owner, even those absent from the billable breakdown.
	owners := make(map[string]struct{})
	for i := range rows {
		if rows[i].Session != "" || rows[i].NativeSession != "" {
			owners[rows[i].Agent] = struct{}{}
		}
	}
	for i := range extra.rows {
		if extra.rows[i].Session != "" {
			owners[extra.rows[i].Agent] = struct{}{}
		}
	}
	sessionAgents := slices.Sorted(maps.Keys(owners))
	if _, err := tx.ExecContext(ctx, "DELETE FROM append_summary; DELETE FROM append_state"); err != nil {
		return err
	}
	var off int64
	var hash string
	if extra.background != nil {
		off, hash = logPosition()
	}
	store := func(s *snapshot) error {
		if hash != "" {
			if err := saveSummary(ctx, tx, s); err != nil {
				return err
			}
		}
		p := s.finish()
		p.SessionAgents = sessionAgents
		p.Clears = clears
		p.compare(rows, now)
		p.includeProbes(extra.rows)
		if preview != nil && clears == clearDigest() {
			preview(Update{Page: p, Stage: "临时预览，正在建立请求索引"})
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO publication VALUES(?,?)", p.Query.Period, data)
		return err
	}
	pending := make([]*snapshot, 0, len(usage.Periods))
	for _, period := range usage.Periods {
		pending = append(pending, newSnapshot(period, now))
	}
	get := func(i int) Request { return project.request(rows[i]) }
	writeDays := func(projected func(int) Request) error {
		return replaceDays(ctx, tx, len(rows), projected, extra.rows, now.Location(), preview)
	}
	// Keep the eager preview on first import. During large refreshes share
	// the exact same projected rows between summaries and day verification.
	parallel := preview == nil && len(rows) >= 1024
	if parallel {
		if err := summarizeDuringWrite(pending, len(rows), get, writeDays); err != nil {
			return err
		}
	} else {
		for i := range rows {
			if i%1024 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			r := get(i)
			k := groupOf(&r)
			active := pending[:0]
			for _, s := range pending {
				if !s.start.IsZero() && r.At.Before(s.start) {
					if err := store(s); err != nil {
						return err
					}
					continue
				}
				if s.end.IsZero() || r.At.Before(s.end) {
					s.add(&r, k)
				}
				active = append(active, s)
			}
			clear(pending[len(active):])
			pending = active
		}
	}
	for _, s := range pending {
		if err := store(s); err != nil {
			return err
		}
	}
	if hash != "" {
		if err := savePosition(ctx, tx, extra.background, off, hash); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO input_state VALUES(1,?)", stamp); err != nil {
		return err
	}
	details, err := json.Marshal(extra.rows)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO probe_cache VALUES(1,?,?)", extra.stamp, details); err != nil {
		return err
	}
	if !parallel {
		if err := writeDays(get); err != nil {
			return err
		}
	}
	if err := ensureHistoryIndexes(ctx, tx); err != nil {
		return err
	}
	if clears != clearDigest() {
		return ErrScopeChanged
	}
	return tx.Commit()
}

// mergeRequests asks for ledger rows once in order. Only the writer touches
// SQLite and the projector. The worker sees those rows before diagnostics
// are merged. An unbuffered handoff lets the writer reuse the previous
// batch as soon as the worker takes the next one, even on very long days.
func summarizeDuringWrite(snapshots []*snapshot, count int, get func(int) Request, write func(func(int) Request) error) error {
	const batchSize = 256
	var buffers [2][batchSize]Request
	batches := make(chan []Request)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for batch := range batches {
			for i := range batch {
				r := &batch[i]
				k := groupOf(r)
				for _, s := range snapshots {
					if (s.start.IsZero() || !r.At.Before(s.start)) && (s.end.IsZero() || r.At.Before(s.end)) {
						s.add(r, k)
					}
				}
			}
		}
	}()
	defer func() {
		close(batches)
		<-done
	}()
	return write(func(i int) Request {
		r := get(i)
		batch := &buffers[i/batchSize%2]
		j := i % batchSize
		batch[j] = r
		if j+1 == batchSize || i+1 == count {
			batches <- batch[:j+1]
		}
		return r
	})
}

// Migrate an earlier index in the publication transaction. Readers keep
// seeing the previous revision until all its days have been reprojected.
func ensureMeasures(ctx context.Context, tx *sql.Tx) error {
	var hasColumns bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='tokens')").Scan(&hasColumns); err != nil {
		return err
	}
	if !hasColumns {
		if _, err := tx.ExecContext(ctx, `
			ALTER TABLE facts ADD COLUMN tokens INTEGER;
			ALTER TABLE facts ADD COLUMN usd REAL;
			ALTER TABLE facts ADD COLUMN has_input INTEGER;
			DROP INDEX IF EXISTS by_time;
			DROP INDEX IF EXISTS by_pair;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasAccount bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='account')").Scan(&hasAccount); err != nil {
		return err
	}
	if !hasAccount {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE facts ADD COLUMN account TEXT; UPDATE daily SET digest=X'';"); err != nil {
			return err
		}
	}
	var hasSums bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('daily') WHERE name='sums')").Scan(&hasSums); err != nil {
		return err
	}
	if !hasSums {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE daily ADD COLUMN sums BLOB;
			ALTER TABLE facts ADD COLUMN remote INTEGER;
			ALTER TABLE facts ADD COLUMN failed_try INTEGER;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasTiming bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='tps')").Scan(&hasTiming); err != nil {
		return err
	}
	if !hasTiming {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE facts ADD COLUMN answer TEXT;
			ALTER TABLE facts ADD COLUMN unpriced INTEGER;
			ALTER TABLE facts ADD COLUMN ttft INTEGER;
			ALTER TABLE facts ADD COLUMN tps REAL;
			ALTER TABLE facts ADD COLUMN up_bytes INTEGER;
			ALTER TABLE facts ADD COLUMN down_bytes INTEGER;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasCache bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='cache_known')").Scan(&hasCache); err != nil {
		return err
	}
	if !hasCache {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE facts ADD COLUMN cache_read INTEGER;
			ALTER TABLE facts ADD COLUMN cache_write INTEGER;
			ALTER TABLE facts ADD COLUMN cache_known INTEGER;
			ALTER TABLE facts ADD COLUMN reasoning INTEGER;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasComputer bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='computer')").Scan(&hasComputer); err != nil {
		return err
	}
	if !hasComputer {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE facts ADD COLUMN computer TEXT;
			ALTER TABLE facts ADD COLUMN label_session TEXT;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasMCP bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='mcp_server')").Scan(&hasMCP); err != nil {
		return err
	}
	if !hasMCP {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE facts ADD COLUMN mcp_server TEXT;
			ALTER TABLE facts ADD COLUMN mcp_tool TEXT;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	var hasSearch bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('facts') WHERE name='search_text')").Scan(&hasSearch); err != nil {
		return err
	}
	if !hasSearch {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE facts ADD COLUMN search_text TEXT;
			DROP INDEX IF EXISTS measure_history;
			DROP INDEX IF EXISTS by_failed_try;
			UPDATE daily SET digest=X'';`); err != nil {
			return err
		}
	}
	// Maintain sparse indexes during loading to avoid a full table scan
	// for each one. The day index also serves deletes and append checks.
	_, err := tx.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS by_mcp ON facts(ts DESC,id,mcp_server,mcp_tool,failed_try,purpose,source) WHERE mcp_server IS NOT NULL;
		CREATE INDEX IF NOT EXISTS by_computer ON facts(computer,ts DESC,id) WHERE computer!='';
		CREATE INDEX IF NOT EXISTS by_failed_try ON facts(ts DESC,id,tokens,usd,outcome) WHERE failed_try=1;
		CREATE INDEX IF NOT EXISTS by_account ON facts(account,ts DESC,id) WHERE account!='';
		DROP INDEX IF EXISTS measure_time;`)
	return err
}

// Build dense indexes in bulk after the first load. Existing indexes stay
// in place for incremental updates. All DDL shares the publication commit.
func ensureHistoryIndexes(ctx context.Context, tx *sql.Tx) error {
	if err := ensureHistoryMeasure(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS by_provider ON facts(provider,ts DESC,id);
		CREATE INDEX IF NOT EXISTS by_agent ON facts(agent,ts DESC,id);
		CREATE INDEX IF NOT EXISTS by_session ON facts(session,ts DESC,id);
		CREATE INDEX IF NOT EXISTS by_route ON facts(route_id,ts DESC,id) WHERE route_id!=0;
		CREATE INDEX IF NOT EXISTS by_outcome ON facts(outcome,ts DESC,id);
		CREATE INDEX IF NOT EXISTS by_through ON facts(ts DESC,id) WHERE source IN ('through','reported');
		CREATE INDEX IF NOT EXISTS measure_pair ON facts(model,provider,ts DESC,id,tokens,usd,outcome);`)
	return err
}

// Older databases already have this index under the same name. Keep
// slow-request filters and totals off the table containing detail blobs.
func ensureHistoryMeasure(ctx context.Context, tx *sql.Tx) error {
	var covered bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*)=3 FROM pragma_index_info('measure_history')
		WHERE name IN ('search_text','ttft','tps')`).Scan(&covered); err != nil || covered {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		DROP INDEX IF EXISTS measure_time;
		DROP INDEX IF EXISTS measure_history;
		CREATE INDEX measure_history ON facts(ts DESC,id,tokens,usd,outcome,source,ttft,tps,search_text);`)
	return err
}

// NULL separates non-billable diagnostics and gateway rejections from
// calls with zero tokens. Handoffs contribute tokens and cost but no call.
func measures(r Request) (tokens, cost any, input bool) {
	switch r.Source {
	case "rejected", usage.SourceProbe, usage.SourceMCP, usage.SourceSearch:
		return nil, nil, false
	}
	if r.Priced {
		cost = r.Cost
	}
	return r.Input + r.Output + r.Read + r.Write, cost, r.Status != "转交" && r.Input+r.Read+r.Write > 0
}

func replaceDays(ctx context.Context, tx *sql.Tx, count int, get func(int) Request, extra []Request, zone *time.Location, report func(Update)) error {
	return writeFacts(ctx, tx, count, get, extra, zone, report, false)
}

func writeFacts(ctx context.Context, tx *sql.Tx, count int, get func(int) Request, extra []Request, zone *time.Location, report func(Update), appendOnly bool) error {
	old := map[string][]byte{}
	var err error
	if !appendOnly {
		saved, err := tx.Query("SELECT day,digest FROM daily")
		if err != nil {
			return err
		}
		defer saved.Close()
		for saved.Next() {
			var d string
			var sum []byte
			if err := saved.Scan(&d, &sum); err != nil {
				return err
			}
			old[d] = sum
		}
		if err := saved.Err(); err != nil {
			return err
		}
	}
	// Any failed batch aborts the entire publication. Let SQLite skip
	// statement-level undo logging inside the outer transaction.
	const insertFact = `INSERT OR ROLLBACK INTO facts(day,ts,model,provider,agent,source,outcome,session,caller,
		upstream_key,route_id,purpose,masked,detail,tokens,usd,has_input,account,remote,failed_try,
		answer,unpriced,ttft,tps,up_bytes,down_bytes,cache_read,cache_write,cache_known,reasoning,computer,label_session,mcp_server,mcp_tool,search_text)
		VALUES`
	const values = "(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)"
	const batchSize = 16
	var insert, batch *sql.Stmt
	var args []any
	// Include unchanged days and diagnostic requests in the same count.
	// Bound redraws even on large imports and keep the committed page
	// authoritative until the transaction succeeds.
	total := count + len(extra)
	step := max(1000, (total+19)/20)
	processed, nextReport := 0, step
	progress := func(count int) {
		processed += count
		if report == nil || processed < nextReport && processed < total {
			return
		}
		report(Update{Stage: fmt.Sprintf("正在建立请求索引  %d / %d", processed, total)})
		nextReport = processed + step
	}
	next := mergeRequests(count, get, extra)
	for block, err := range prepareDays(ctx, next, zone, total >= 4096 && len(old) == 0) {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		day, chunk, digest := block.day, block.rows, block.digest
		data, starts := block.data.Bytes(), block.starts
		previous := old[day]
		delete(old, day)
		if len(previous) > sha256.Size && sameDay(previous, data, zone) {
			if _, err := tx.ExecContext(ctx, "UPDATE daily SET digest=? WHERE day=?", digest, day); err != nil {
				return err
			}
			previous = digest
		}
		if bytes.Equal(previous, digest) {
			progress(len(chunk))
			continue
		}
		// The common case is a few strictly newer rows. Verify every
		// previous byte and the boundary timestamp before retaining IDs:
		// tied timestamps must still sort in the ledger's original order.
		insertCount := len(chunk)
		if len(previous) > 0 {
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM facts WHERE day=?", day).Scan(&count); err != nil {
				return err
			}
			firstOld := len(chunk) - count
			if count > 0 && firstOld > 0 && chunk[firstOld-1].At.After(chunk[firstOld].At) &&
				sameDay(previous, data[starts[firstOld]:], zone) {
				insertCount = firstOld
				progress(count)
			}
		}
		if !appendOnly && insertCount == len(chunk) {
			if _, err = tx.ExecContext(ctx, "DELETE FROM facts WHERE day=?", day); err != nil {
				return err
			}
		}
		// Reuse one statement for full batches. Keep the single-row form
		// for small appends and tails without preparing every possible size.
		if insertCount%batchSize != 0 && insert == nil {
			insert, err = tx.PrepareContext(ctx, insertFact+values)
			if err != nil {
				return err
			}
			defer insert.Close()
		}
		if insertCount >= batchSize && batch == nil {
			batch, err = tx.PrepareContext(ctx, insertFact+values+strings.Repeat(","+values, batchSize-1))
			if err != nil {
				return err
			}
			defer batch.Close()
			args = make([]any, 0, batchSize*strings.Count(values, "?"))
		}
		full := insertCount / batchSize * batchSize
		for i, r := range chunk[:insertCount] {
			outcome := "success"
			switch r.Status {
			case "转交":
				outcome = "attempt"
			case "取消":
				outcome = "canceled"
			case "重试成功":
				outcome = "retried"
			case "失败", "拒绝", "限流":
				outcome = "failed"
			}
			tokens, cost, input := measures(r)
			answer := usage.Picked(r.Model, r.Served)
			if answer == "" {
				answer = r.Model
			}
			unpriced := !r.Priced && (r.Input+r.Output > 0 || r.Billable)
			var ttft int64
			if r.timed() {
				ttft = r.TTFT
			}
			var server, tool any
			if r.Source == usage.SourceMCP {
				server, tool = r.MCPServer, r.Requested
			}
			detail := data[starts[i] : starts[i+1]-1] // omit Encoder's newline
			args = append(args, day, r.At.UnixNano(), strings.ToLower(r.Model), r.Provider, r.Agent, r.Source, outcome,
				r.Session, r.Caller, r.UpstreamKey, r.Route, usage.PurposeOf(r.Kind), r.Masking > 0, detail, tokens, cost, input,
				r.Account, r.Remote, r.FailedTry, strings.ToLower(answer), unpriced, ttft, r.TPS, r.UpBytes, r.DownBytes,
				r.Read, r.Write, r.cacheKnown(), r.Reasoning, r.Computer, r.LabelSession, server, tool, r.searchText())
			stmt, n := insert, 1
			if i < full {
				if (i+1)%batchSize != 0 {
					continue
				}
				stmt, n = batch, batchSize
			}
			if _, err = stmt.ExecContext(ctx, args...); err != nil {
				return err
			}
			args = args[:0]
			progress(n)
		}
		sums := block.sums
		if sums == nil {
			sums, err = encodeHours(chunk, zone)
			if err != nil {
				return err
			}
		}
		if appendOnly {
			var prior, previous []byte
			err = tx.QueryRowContext(ctx, "SELECT sums,digest FROM daily WHERE day=?", day).Scan(&prior, &previous)
			if err == nil {
				digest = appendDigest(previous, data, zone)
				sums, err = extendHours(sums, prior, zone)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO daily(day,digest,sums) VALUES(?,?,?)", day, digest, sums); err != nil {
			return err
		}
	}
	for day := range old {
		if _, err = tx.Exec("DELETE FROM facts WHERE day=?", day); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM daily WHERE day=?", day); err != nil {
			return err
		}
	}
	return nil
}

// Cached pages and all slices they contain are immutable. The revision and
// the rows come from the same read transaction, including across processes.
func (x *Index) cached(generation int64, q Query) *Page {
	x.mu.Lock()
	defer x.mu.Unlock()
	if generation != x.generation {
		return nil
	}
	return x.pages[q]
}

// A restored list may start in the middle, and eviction can drop page
// one. Any page of the same selection has the full totals and MCP tally.
func (x *Index) cachedSelection(summary *Page, q Query) *Page {
	x.mu.Lock()
	defer x.mu.Unlock()
	if summary.Revision != x.generation {
		return nil
	}
	for key, page := range x.pages {
		key.Offset = 0
		if key == q && page.From == summary.From && page.Until == summary.Until && !page.rollingExpired() {
			return page
		}
	}
	return nil
}

func (x *Index) remember(generation int64, q Query, p *Page) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if generation < x.generation {
		return
	}
	if generation != x.generation || x.pages == nil {
		x.generation = generation
		x.pages = make(map[Query]*Page)
		x.plots = plotCache{}
	}
	if len(x.pages) >= 48 {
		for key := range x.pages {
			if !key.Overview() || key.Period.IsRange() || key.Period.Last() > 0 {
				delete(x.pages, key)
			}
		}
	}
	x.pages[q] = p
}

func (p *Page) Current() bool {
	period := p.Query.Period
	if p.Clears != clearDigest() {
		return false
	}
	if period.Last() > 0 {
		return true
	}
	return period == usage.All || p.From == period.Since(time.Now().In(usage.Zone(""))).UnixNano()
}

func (x *Index) Read(ctx context.Context, q Query) (*Page, error) {
	if err := q.resolveLabel(); err != nil {
		return nil, err
	}
	tx, err := x.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var generation int64
	if err := tx.QueryRowContext(ctx, "SELECT generation FROM revision WHERE id=1").Scan(&generation); err != nil {
		return nil, err
	}
	if hit := x.cached(generation, q); hit != nil && !hit.rollingExpired() {
		if !hit.Current() {
			return nil, sql.ErrNoRows
		}
		return hit, nil
	}
	summary, err := x.summary(ctx, tx, generation, q.Period)
	if err != nil {
		return nil, err
	}
	if q.Overview() {
		return summary, nil
	}
	p := *summary
	p.Query = q
	where, args := q.condition(summary)
	q0 := q
	q0.Offset = 0
	if q0 == (Query{Period: q.Period, Through: true}) && summary.Through != nil {
		gw := summary.Through
		p.Total, p.Selection = gw.Total, gw.Selection
		if q.Offset == 0 && len(gw.Rows) == min(gw.Total, PageSize) {
			p.Rows = gw.Rows
			x.remember(generation, q, &p)
			return &p, nil
		}
	} else if !q0.Overview() {
		if cached := x.cachedSelection(summary, q0); cached != nil {
			p.Total, p.Selection = cached.Total, cached.Selection
			p.Tools, p.ToolFailures, p.toolsAt = cached.Tools, cached.ToolFailures, cached.toolsAt
		} else if q.PicksMCP() {
			if err := p.readMCPTools(ctx, tx, where, args); err != nil {
				return nil, err
			}
		} else if selection, ok := q0.groupSelection(summary); ok {
			p.Selection = selection
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM facts"+where, args...).Scan(&p.Total); err != nil {
				return nil, err
			}
		} else if err := tx.QueryRowContext(ctx, `SELECT count(*),count(tokens) FILTER(WHERE outcome!='attempt'),
			coalesce(sum(tokens),0),total(usd) FROM facts`+where, args...).Scan(&p.Total, &p.Selection.Calls, &p.Selection.Tokens, &p.Selection.Cost); err != nil {
			return nil, err
		}
	}
	p.Query.Offset = max(0, min(q.Offset, (p.Total-1)/PageSize*PageSize))
	p.Rows, err = readRows(ctx, tx, where, args, p.Query.Offset, p.Total)
	if err != nil {
		return nil, err
	}
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	x.remember(generation, q, &p)
	return &p, nil
}

// A single quick filter already has its usage in the period breakdown.
// Count rows separately on the index: handoffs and diagnostics can make
// the length of the list differ from the number of calls.
func (q Query) groupSelection(summary *Page) (KeyUse, bool) {
	var groups []Group
	var id string
	switch q {
	case Query{Period: q.Period, Provider: q.Provider}:
		groups, id = summary.Providers, q.Provider
	case Query{Period: q.Period, Agent: q.Agent}:
		groups, id = summary.Agents, q.Agent
	case Query{Period: q.Period, Model: q.Model}:
		groups, id = summary.Models, strings.ToLower(q.Model)
	default:
		return KeyUse{}, false
	}
	if id == "" || strings.Contains(id, usage.PickSep) {
		return KeyUse{}, false
	}
	for i := range groups {
		g := &groups[i]
		if g.ID == id {
			return KeyUse{Calls: g.Calls, Tokens: g.Tokens, Cost: g.Cost}, true
		}
	}
	return KeyUse{}, false
}

func readRows(ctx context.Context, tx *sql.Tx, where string, args []any, offset, total int) ([]Request, error) {
	limit := min(PageSize, total-offset)
	if limit == 0 {
		return []Request{}, nil
	}
	// Start at the nearer end of the same snapshot. Reverse both sort
	// keys so a page boundary can split a run of identical timestamps.
	order := "ts DESC,id"
	if tail := total - offset - limit; tail < offset {
		order, offset = "ts,id DESC", tail
	}
	// Some filters span several index ranges. Sort only keys, then fetch
	// the page's details in display order.
	rs, err := tx.QueryContext(ctx, `SELECT detail FROM facts WHERE id IN (
		SELECT id FROM facts`+where+" ORDER BY "+order+` LIMIT ? OFFSET ?
	) ORDER BY ts DESC,id`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	rows := make([]Request, 0, limit)
	for rs.Next() {
		var b []byte
		var r Request
		if err := rs.Scan(&b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	return rows, rs.Err()
}

func (q Query) condition(p *Page) (string, []any) {
	where := " WHERE 1=1"
	var args []any
	// A chart pick narrows only the table and its export. The calendar
	// can point outside the current preset, including on another year.
	if q.Pick.Active() {
		q.Since, q.Before = q.Pick.From, q.Pick.Until
	} else if p.Until != 0 {
		where += " AND ts>=? AND ts<?"
		args = append(args, p.From, p.Until)
	}
	if q.Rank.By != "" {
		col := rankColumn(q.Rank.By)
		if col == "" {
			where += " AND 0"
		} else {
			where += " AND " + col + "=?"
			args = append(args, q.Rank.ID)
			if q.Rank.By == "modelAt" {
				where += " AND provider=?"
				args = append(args, q.Rank.Provider)
			}
		}
	}
	for _, v := range []struct{ col, value string }{{"model", strings.ToLower(q.Model)}, {"answer", strings.ToLower(q.Answer)}, {"provider", q.Provider}, {"agent", q.Agent}, {"source", q.Source}, {"session", q.Session}, {"caller", q.Caller}, {"upstream_key", q.UpstreamKey}, {"purpose", q.Purpose}, {"account", q.Account}} {
		if v.value != "" {
			if v.col == "caller" && v.value == usage.NoCallerKey {
				where += " AND caller=''"
				continue
			}
			if (v.col == "model" || v.col == "provider" || v.col == "agent" || v.col == "session") && strings.Contains(v.value, usage.PickSep) {
				values := strings.Split(v.value, usage.PickSep)
				where += " AND " + v.col + " IN (?" + strings.Repeat(",?", len(values)-1) + ")"
				for _, id := range values {
					args = append(args, id)
				}
				continue
			}
			where += " AND " + v.col + "=?"
			if v.col == "caller" || v.col == "upstream_key" || v.col == "account" {
				where += " AND " + v.col + "!=''"
			}
			args = append(args, v.value)
		}
	}
	if q.PicksMCP() {
		where += " AND mcp_server IS NOT NULL"
		for _, f := range []struct{ col, value string }{{"mcp_server", q.MCPServer}, {"mcp_tool", q.MCPTool}} {
			if f.value != "" {
				where += " AND " + f.col + "=?"
				if f.value == UnnamedMCP {
					f.value = ""
				}
				args = append(args, f.value)
			}
		}
	}
	switch q.Outcome {
	case "failed":
		where += " AND failed_try=1"
	case "success":
		// Success usually covers most rows. Unary + keeps SQLite from
		// picking by_outcome and sorting two ranges back into time order.
		where += " AND +outcome IN ('success','retried')"
	case "":
	default:
		where += " AND outcome=?"
		args = append(args, q.Outcome)
	}
	// Match the contributing records, including billed handoffs but
	// excluding diagnostics and local rejections from metric drill-downs.
	if q.Measure != "" {
		where += " AND tokens IS NOT NULL"
		switch q.Measure {
		case "cache-read":
			where += " AND cache_read>0"
		case "cache-write":
			where += " AND cache_write>0"
		case "cache-miss":
			where += " AND has_input=1 AND cache_known=1 AND cache_read=0"
		case "cache-unknown":
			where += " AND has_input=1 AND cache_known=0"
		case "reasoning":
			where += " AND reasoning>0"
		case "timed":
			where += " AND ttft>0"
		case "unpriced":
			where += " AND unpriced=1"
		default:
			where += " AND 0"
		}
	}
	if q.MinTTFT > 0 {
		where += " AND ttft>=?"
		args = append(args, q.MinTTFT)
	}
	if q.MaxTPS > 0 {
		// A missing measurement or an estimated lower bound has tps=0.
		where += " AND tps>0 AND tps<=?"
		args = append(args, q.MaxTPS)
	}
	switch q.Computer {
	case "":
	case usage.ThisComputer:
		where += " AND remote=0"
	case usage.OtherComputers:
		where += " AND remote=1"
	default:
		where += " AND computer=? AND computer!=''"
		args = append(args, q.Computer)
	}
	if q.Label != "" {
		where += " AND coalesce(nullif(label_session,''),session) IN (SELECT value FROM json_each(?))"
		args = append(args, q.labelMembers)
	}
	if q.Through {
		where += " AND source IN ('through','reported')"
	}
	if q.Route != 0 {
		where += " AND route_id=? AND route_id!=0"
		args = append(args, q.Route)
	}
	if q.Masked {
		where += " AND masked=1"
	}
	if q.Since != 0 {
		where += " AND ts>=?"
		args = append(args, q.Since)
	}
	if q.Before != 0 {
		where += " AND ts<?"
		args = append(args, q.Before)
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		// Match full session IDs through the existing scope-specific index.
		// Keep the raw ID out of both the database and the search projection.
		sessions := make([]string, 0, len(p.SessionAgents))
		for _, agent := range p.SessionAgents {
			sessions = append(sessions, SessionID(agent, search))
		}
		ids, _ := json.Marshal(sessions)
		where += ` AND (instr(search_text,?) OR id IN (
			SELECT id FROM facts WHERE session IN (SELECT value FROM json_each(?))
		))`
		args = append(args, strings.ToLower(search), string(ids))
	}
	return where, args
}

func (x *Index) summary(ctx context.Context, tx *sql.Tx, generation int64, period usage.Period) (*Page, error) {
	base := Query{Period: period}
	summary := x.cached(generation, base)
	if (summary == nil || summary.rollingExpired()) && (period.IsRange() || period.Last() > 0) {
		return x.rangeSummary(ctx, tx, generation, period)
	}
	if summary == nil {
		var data []byte
		if err := tx.QueryRowContext(ctx, "SELECT page FROM publication WHERE period=?", period).Scan(&data); err != nil {
			return nil, err
		}
		summary = new(Page)
		if err := json.Unmarshal(data, summary); err != nil {
			return nil, err
		}
		if summary.Version != projectionVersion || len(summary.Rows) != min(summary.Total, PageSize) {
			return nil, sql.ErrNoRows
		}
		if summary.Query != base || summary.Updated.IsZero() {
			return nil, errors.New("用量快照无效")
		}
		summary.Revision = generation
		x.remember(generation, base, summary)
	}
	if !summary.Current() {
		return nil, sql.ErrNoRows
	}
	return summary, nil
}
