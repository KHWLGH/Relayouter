package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const (
	relayouter = "relayouter"
	magpie     = "magpie"
)

type task struct {
	Engine    string
	WithChart bool
	Warmup    int
	Repeat    int
	Cases     []scenario
}

type trial struct {
	Open, Refresh int64
	Restart       int64
	First         []int64
	Warm          [][]int64
}

func (t trial) timeToFirst() int64 {
	return t.Open + t.Refresh + t.First[0]
}

// The launcher has already set the process environment and working directory.
// Resolve the portable profile before any settings or ledger access.
func useFixture() error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	home, err := appdir.Home()
	if err != nil || home != root || os.Getenv("XDG_CONFIG_HOME") != root {
		return fmt.Errorf("worker requires an isolated home")
	}
	appdir.UseExecutable(filepath.Join(root, "history.exe"))
	data := filepath.Join(root, "data")
	if appdir.Portable() != data || appdir.Config() != data || appdir.Cache() != filepath.Join(data, "cache") ||
		settings.Path() != filepath.Join(data, "settings.json") || usage.Path() != filepath.Join(data, "usage.jsonl") ||
		appdir.CodexHome() != filepath.Join(root, ".codex") || appdir.ClaudeDir() != filepath.Join(root, ".claude") {
		return fmt.Errorf("unexpected worker storage paths")
	}
	return nil
}

func worker() error {
	var job task
	if err := json.NewDecoder(os.Stdin).Decode(&job); err != nil {
		return err
	}
	if err := useFixture(); err != nil {
		return err
	}
	result, err := measure(job)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func measure(job task) (result trial, err error) {
	ctx := context.Background()
	var index *stats.Index
	switch job.Engine {
	case relayouter:
		var cache stats.Cache
		start := tick()
		cache, err = stats.Open()
		if err != nil {
			return result, err
		}
		index, err = cache.Index()
		if err != nil {
			return result, err
		}
		result.Open = elapsedNS(start)
		defer func() {
			if closeErr := index.Close(); err == nil {
				err = closeErr
			}
		}()
		start = tick()
		if err := index.Refresh(ctx, false, nil); err != nil {
			return result, err
		}
		result.Refresh = elapsedNS(start)
	case magpie:
		// The request API builds its own state lazily on the first call.
	default:
		return result, fmt.Errorf("unknown engine %q", job.Engine)
	}

	result.First = make([]int64, len(job.Cases))
	result.Warm = make([][]int64, len(job.Cases))
	reader := pageReader{index: index, withChart: job.WithChart}
	// Visit every distinct page once before any additional warm-up or repeat.
	for pass := 0; pass <= job.Warmup+job.Repeat; pass++ {
		for i, c := range job.Cases {
			ns, err := reader.readPage(ctx, c)
			if err != nil {
				return result, fmt.Errorf("%s pass %d: %w", c.Name, pass, err)
			}
			switch {
			case pass == 0:
				result.First[i] = ns
			case pass > job.Warmup:
				result.Warm[i] = append(result.Warm[i], ns)
			}
		}
	}
	return result, nil
}

type pageReader struct {
	index     *stats.Index
	withChart bool
	shown     *stats.RequestPlot
}

// Stop the timer before normalization and validation. Never sort the answer:
// the API must itself return the expected slice in newest-first order.
func (reader *pageReader) readPage(ctx context.Context, c scenario) (int64, error) {
	if reader.index != nil {
		q := stats.Query{Period: usage.All, Offset: c.Offset, Provider: c.Provider, Model: c.Model}
		if c.Failed {
			q.Outcome = "failed"
		}
		start := tick()
		p, err := reader.index.Read(ctx, q)
		if err == nil && reader.withChart {
			// Mirror Explorer.UsePlot for the visible trend. Changing only
			// the offset keeps that chart. All other reuse belongs to ReadPlot.
			spec := p.PlotSpec(false, 0, time.Now().In(usage.Zone("")))
			spec.Split = "model"
			if reader.shown == nil || reader.shown.Spec != spec {
				reader.shown, err = reader.index.ReadPlot(ctx, spec)
			}
		}
		ns := elapsedNS(start)
		if err != nil {
			return 0, err
		}
		if err := c.check(p.Query.Period, p.Query.Offset, p.Total, p.Selection.Calls, p.Selection.Tokens, len(p.Rows)); err != nil {
			return 0, err
		}
		if reader.withChart {
			if err := c.checkPlot(reader.shown); err != nil {
				return 0, err
			}
		}
		for i := range p.Rows {
			r := &p.Rows[i]
			got := row{
				At: r.At.UnixNano(), Route: r.Route, Agent: r.Agent, Provider: r.Provider, Model: r.Model,
				Status: r.Code, Tries: r.Attempt, Input: r.Input, Output: r.Output, Read: r.Read,
				Write: r.Write, Millis: r.Duration, TTFT: r.TTFT,
			}
			if err := c.checkRow(i, got); err != nil {
				return 0, err
			}
		}
		return ns, nil
	}

	f := usage.Filter{Provider: c.Provider, Model: c.Model, Failed: c.Failed}
	start := tick()
	p, err := magpiePage(ctx, f, c.Offset)
	ns := elapsedNS(start)
	if err != nil {
		return 0, err
	}
	if p.Unread != "" {
		return 0, fmt.Errorf("Magpie ledger unread: %s", p.Unread)
	}
	if err := c.check(p.Period, p.Offset, p.Total, p.Calls, p.AllTokens(), len(p.Rows)); err != nil {
		return 0, err
	}
	if reader.withChart {
		if err := c.checkSeries(p.Bucket, p.Series); err != nil {
			return 0, err
		}
	}
	for i := range p.Rows {
		if err := c.checkRow(i, recordRow(&p.Rows[i].Record)); err != nil {
			return 0, err
		}
	}
	return ns, nil
}

// Match the request-scoped read holds in Magpie's internal/gui/api.go (held).
// Release them between calls, including adjacent calls to the same page.
func magpiePage(ctx context.Context, f usage.Filter, offset int) (usageapi.Ledger, error) {
	defer provider.Hold()()
	defer filememo.Hold()()
	defer sessions.Ask()()
	f.Zone = usage.Zone("")
	return usageapi.LedgerPageOf(ctx, usage.All, f, offset, stats.PageSize, nil)
}

func (c scenario) check(period usage.Period, offset, total, calls, tokens, returned int) error {
	if period != usage.All || offset != c.Offset || total != c.Total || calls != c.Total || tokens != c.Tokens || returned != len(c.Want) {
		return fmt.Errorf("got period=%s offset=%d total=%d calls=%d tokens=%d rows=%d, want %s/%d/%d/%d/%d/%d",
			period, offset, total, calls, tokens, returned, usage.All, c.Offset, c.Total, c.Total, c.Tokens, len(c.Want))
	}
	return nil
}

func (c scenario) checkRow(i int, got row) error {
	if got != c.Want[i] {
		return fmt.Errorf("row %d: got %+v, want %+v", c.Offset+i, got, c.Want[i])
	}
	return nil
}
