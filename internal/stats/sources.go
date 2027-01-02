package stats

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/probelog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

type sourceState struct {
	gateway, all, fixed, background []byte
	hasLog                          bool
	listing                         *sessions.CallSourceList
}

func stampSession(h io.Writer, s *sessions.CallSource) {
	fmt.Fprintf(h, "%q/%q/%q/%d/%d/%d;", s.Path, s.Agent, s.Key, s.Size, s.Modified.UnixNano(), s.Changed.UnixNano())
}

func stampFile(h io.Writer, name string, info fs.FileInfo) {
	fmt.Fprintf(h, "%q/%d/%d;", name, info.Size(), info.ModTime().UnixNano())
}

func stampFiles(h io.Writer, path string) (bool, error) {
	found := false
	err := filepath.WalkDir(path, func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			if name == path && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if e.IsDir() {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		stampFile(h, name, info)
		found = true
		return nil
	})
	return found, err
}

// Magpie's SourcesStamp includes a process-local seed. Hash its persisted
// input metadata instead so reopening an idle installation can skip a rebuild.
func sourceFingerprint(ctx context.Context, zone *time.Location) (sourceState, error) {
	var state sourceState
	// The second digest excludes only the active log. An append must
	// still prove its own prefix and match every other input exactly.
	primary, background := sha256.New(), sha256.New()
	h := io.MultiWriter(primary, background)
	fmt.Fprintf(h, "projection-%d/%d/%x/%s/", projectionVersion, PageSize, clearDigest(), usage.SummaryStateKey(zone))
	if clearKey != nil {
		fmt.Fprintf(h, "%q/", clearKey())
	}
	// The active log is one file. Treating it as a directory tree would
	// make an empty directory indistinguishable from a missing log.
	logPath := usage.Path()
	info, err := os.Stat(logPath)
	if err == nil {
		if !info.Mode().IsRegular() {
			return state, ErrLedgerRead
		}
		stampFile(primary, logPath, info)
		state.hasLog = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, fmt.Errorf("%w: %w", ErrLedgerRead, err)
	}
	archived, err := stampFiles(h, filepath.Join(filepath.Dir(logPath), "usage-archive"))
	if err != nil {
		return state, fmt.Errorf("%w: %w", ErrLedgerRead, err)
	}
	state.hasLog = state.hasLog || archived
	state.gateway = primary.Sum(nil)
	if ctx.Err() != nil {
		return state, ctx.Err()
	}
	if _, err := stampFiles(h, usage.OthersDir()); err != nil {
		return state, err
	}
	listing := sessions.ListCallSources()
	state.listing = listing
	h.Write([]byte(sessions.CallCacheVersion()))
	if err := json.NewEncoder(h).Encode(listing.Identities); err != nil {
		return state, err
	}
	recent := recentSources(listing)
	for _, s := range listing.Sources[:len(listing.Sources)-len(recent)] {
		stampSession(h, s)
	}
	state.fixed = primary.Sum(nil)
	for _, s := range recent {
		stampSession(h, s)
	}
	state.all = primary.Sum(nil)
	state.background = background.Sum(nil)
	return state, ctx.Err()
}

func localTranscript(s *sessions.CallSource) bool {
	return s.WSL == "" && !strings.HasPrefix(s.Key, "kept:") && strings.HasSuffix(s.Path, ".jsonl") &&
		(s.Agent == "codex" || s.Agent == "claude" || s.Agent == "agy")
}

// Use the same timestamp hints as sessions.Calls. Modified can lag behind
// an open rollout on NTFS, or be rounded down to the previous second.
func previewSources(files []*sessions.CallSource, now time.Time) (recent, history []*sessions.CallSource) {
	since := usage.Today.Since(now).AddDate(0, 0, -1).Add(-time.Second)
	for _, f := range files {
		if f.Modified.Before(since) && f.Changed.Before(since) && f.Latest.Before(since) {
			history = append(history, f)
		} else {
			recent = append(recent, f)
		}
	}
	return recent, history
}

// A running agent appends tool output, partial messages and UI events in
// between calls. Recheck only the hot sources with Magpie's incremental
// parser. Preserve order as it decides which copy of a message is billed.
// Only digests cross a process boundary, never paths or session content.
func (s sourceState) callStamp(ctx context.Context) ([]byte, error) {
	h := sha256.New()
	h.Write(s.fixed)
	encoder := json.NewEncoder(h)
	for _, file := range recentSources(s.listing) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !localTranscript(file) || !sessions.Reads(file.Agent) {
			stampSession(h, file)
			continue
		}
		calls := sessions.ReadCallSource(*file)
		if len(calls) == 0 {
			// A missing or unreadable file must never be treated as an
			// unchanged empty session on a later retry.
			stampSession(h, file)
			continue
		}
		fmt.Fprintf(h, "%q/%q/%q/calls:", file.Path, file.Agent, file.Key)
		for i := range calls {
			if err := encoder.Encode(&calls[i]); err != nil {
				return nil, err
			}
		}
	}
	return h.Sum(slices.Clip(s.all)), ctx.Err()
}

type probes struct {
	background []byte
	rows       []Request
	stamp      []byte
}

// QueryPage lists Magpie's own tests, MCP and search calls. LedgerOfAt
// deliberately excludes them from tokens, cost, budgets and charts.
func (x *Index) diagnostics(ctx context.Context, state sourceState, zone *time.Location) (probes, error) {
	out := probes{stamp: state.gateway}
	if !state.hasLog {
		return out, nil
	}
	var data []byte
	err := x.db.QueryRowContext(ctx, "SELECT details FROM probe_cache WHERE id=1 AND stamp=?", state.gateway).Scan(&data)
	if err == nil && json.Unmarshal(data, &out.rows) == nil {
		return out, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return probes{}, err
	}
	out.rows = nil
	rows, ok, err := logProbes(ctx)
	if err != nil {
		return probes{}, err
	}
	if ok {
		out.rows = rows
		return out, nil
	}
	project := newProjector()
	for _, kind := range []string{probelog.KindTest, probelog.KindDetect, probelog.KindList, usage.KindMCP, "web_search"} {
		filter := usage.Filter{Purpose: usage.PurposeOf(kind), Zone: zone}
		for offset := 0; ; {
			page, err := usage.QueryPageContext(ctx, usage.All, filter, offset, 500)
			if err != nil {
				return probes{}, err
			}
			for _, r := range page.Rows {
				if r.IsProbe() {
					out.rows = append(out.rows, project.request(r))
				}
			}
			offset += len(page.Rows)
			if offset >= page.Total || len(page.Rows) == 0 {
				break
			}
		}
	}
	slices.SortStableFunc(out.rows, func(a, b Request) int { return b.At.Compare(a.At) })
	return out, nil
}

// Magpie's request API also builds a session/price index on each cold
// probe query. Decode just the diagnostic lane of its ordered local log.
// If rotation is in progress or an old provider needs site matching, let
// the standard API perform the full reconstruction.
func logProbes(ctx context.Context) ([]Request, bool, error) {
	dir := filepath.Join(filepath.Dir(usage.Path()), "usage-archive")
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	var parts []string
	last := ""
	for _, f := range files {
		name := strings.TrimSuffix(f.Name(), ".gz")
		if f.IsDir() || len(name) != len("usage-000001.jsonl") || !strings.HasPrefix(name, "usage-") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		if n, e := strconv.Atoi(name[6:12]); e != nil || n <= 0 {
			continue
		}
		if last == name {
			return nil, false, nil
		}
		last = name
		parts = append(parts, filepath.Join(dir, f.Name()))
	}
	renames := provider.UsageRenames()
	scan := probeScan{ordinary: make(map[int64]int)}
	for _, path := range append(parts, usage.Path()) {
		ok, err := probePart(ctx, path, renames, &scan)
		if err != nil || !ok {
			return nil, false, err
		}
	}
	var out []Request
	project := newProjector()
	// Walk in reverse log order, applying Magpie's clear marks and aliases.
	local := usage.Filter{Computer: usage.ThisComputer}
	for i := len(scan.rows) - 1; i >= 0; i-- {
		row := scan.rows[i]
		kept := (usage.Ledgered{Rows: []usage.Row{row}}).Filtered(local)
		if len(kept.Rows) == 0 {
			continue
		}
		r := project.request(row)
		r.LogAhead = scan.ordinary[row.Time.UnixNano()] - scan.before[i]
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b Request) int { return b.At.Compare(a.At) })
	return out, true, nil
}

// A web search and the model call it accompanies can start at exactly
// the same nanosecond. Magpie orders a tie by descending log offset.
// Keep a counter only for timestamps with diagnostics, across rotations.
type probeScan struct {
	rows     []usage.Row
	before   []int
	ordinary map[int64]int
}

func (s *probeScan) countOrdinary(line []byte) {
	if len(s.ordinary) == 0 {
		return
	}
	var at time.Time
	_, suffix, ok := bytes.Cut(line, []byte(`"t":"`))
	if ok {
		stamp, _, found := bytes.Cut(suffix, []byte{'"'})
		if !found {
			return
		}
		parsed, err := time.Parse(time.RFC3339Nano, string(stamp))
		if err != nil {
			return
		}
		at = parsed
	} else {
		var v struct {
			At time.Time `json:"t"`
		}
		if json.Unmarshal(line, &v) != nil {
			return
		}
		at = v.At
	}
	key := at.UnixNano()
	if _, watched := s.ordinary[key]; watched {
		s.ordinary[key]++
	}
}

func probePart(ctx context.Context, path string, renames provider.Renames, scan *probeScan) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	var reader io.Reader = file
	if strings.HasSuffix(path, ".gz") {
		z, err := gzip.NewReader(file)
		if err != nil {
			return false, err
		}
		defer z.Close()
		reader = z
	}
	buf := bufio.NewReaderSize(reader, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		line, err := buf.ReadSlice('\n')
		if err == io.EOF {
			break
		}
		if err == bufio.ErrBufferFull {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !bytes.Contains(line, []byte(`"source"`)) && !bytes.Contains(line, []byte(`\u`)) {
			scan.countOrdinary(line)
			continue
		}
		var r usage.Record
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		if !r.IsProbe() {
			scan.countOrdinary(line)
			continue
		}
		if r.Kind == probelog.KindList && r.Status >= 200 && r.Status < 400 && r.Error == "" {
			continue
		}
		switch r.Source {
		case usage.SourceProbe:
			id := renames.ProbeOf(r.Provider, r.Time)
			if id == r.Provider && strings.EqualFold(id, r.Host) && !renames.OnHost(r.Host) {
				return false, nil
			}
			r.Provider = id
		case usage.SourceMCP:
			if r.Provider != "" {
				r.Provider = renames.Of(r.Provider, r.Time)
			}
		}
		if r.Computer != "" {
			return false, nil
		}
		key := r.Time.UnixNano()
		prior := scan.ordinary[key]
		scan.ordinary[key] = prior
		scan.before = append(scan.before, prior)
		scan.rows = append(scan.rows, usage.Row{Record: r, Source: r.Source})
	}
	return true, nil
}

func (p *Page) includeProbes(extra []Request) {
	if len(extra) == 0 {
		return
	}
	within := extra
	if p.Until != 0 {
		for len(within) > 0 && within[0].At.UnixNano() >= p.Until {
			within = within[1:]
		}
		n := 0
		for n < len(within) && within[n].At.UnixNano() >= p.From {
			n++
		}
		within = within[:n]
	}
	for _, r := range within {
		key := usage.PurposeOf(r.Kind)
		if !slices.Contains(p.Purposes, key) {
			p.Purposes = append(p.Purposes, key)
		}
	}
	slices.Sort(p.Purposes)
	p.Diagnostic = len(within)
	p.Total += p.Diagnostic
	if len(within) == 0 {
		return
	}
	first := p.Rows
	next := mergeRequests(len(first), func(i int) Request { return first[i] }, within)
	p.Rows = make([]Request, 0, min(PageSize, p.Total))
	for len(p.Rows) < PageSize {
		r, ok := next()
		if !ok {
			break
		}
		p.Rows = append(p.Rows, r)
	}
}

// Use the same merge at the page boundary and in SQLite. Local sessions
// follow gateway rows with the same timestamp, as in Magpie's request log.
func mergeRequests(count int, get func(int) Request, probes []Request) func() (Request, bool) {
	var current Request
	i, ahead := 0, 0
	if count > 0 {
		current = get(0)
	}
	return func() (Request, bool) {
		if len(probes) > 0 {
			p := probes[0]
			if i == count || p.At.After(current.At) || p.At.Equal(current.At) && (p.LogAhead <= ahead || current.Source == usage.SourceSession) {
				probes = probes[1:]
				return p, true
			}
		}
		if i == count {
			return Request{}, false
		}
		row := current
		i++
		if i < count {
			current = get(i)
			if current.At.Equal(row.At) {
				ahead++
			} else {
				ahead = 0
			}
		}
		return row, true
	}
}

// The first digest covers exact file metadata, the second the calls it
// produced. Earlier indexes store only the first and are refreshed once.
func (x *Index) inputs(ctx context.Context, s sourceState, clears [32]byte) (stamp []byte, unchanged bool, err error) {
	var previous []byte
	err = x.db.QueryRowContext(ctx, "SELECT stamp FROM input_state WHERE id=1 AND (SELECT count(*) FROM publication)=?", len(usage.Periods)).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	stamp = previous
	if len(previous) != 2*sha256.Size || !bytes.Equal(previous[:sha256.Size], s.all) {
		stamp, err = s.callStamp(ctx)
		if err != nil || len(previous) != len(stamp) || !bytes.Equal(previous[sha256.Size:], stamp[sha256.Size:]) {
			return stamp, false, err
		}
	}
	if clears != clearDigest() {
		return nil, false, ErrScopeChanged
	}
	if bytes.Equal(previous, stamp) {
		return stamp, true, ctx.Err()
	}
	// Under publish.lock the revision and every stored page are still
	// valid. Remember the new metadata so the next check needs no parses.
	_, err = x.db.ExecContext(ctx, "UPDATE input_state SET stamp=? WHERE id=1", stamp)
	return stamp, true, err
}
