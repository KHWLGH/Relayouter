package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type report struct {
	Schema         int                 `json:"schema"`
	Started        time.Time           `json:"started_utc"`
	Runtime        map[string]string   `json:"runtime"`
	Magpie         string              `json:"magpie_version"`
	ExecutableHash string              `json:"benchmark_exe_sha256"`
	Options        options             `json:"options"`
	LedgerHash     string              `json:"usage_jsonl_sha256"`
	Newest         time.Time           `json:"newest_utc"`
	Period         usage.Period        `json:"period"`
	Sort           string              `json:"sort"`
	PageSize       int                 `json:"page_size"`
	Queries        []query             `json:"validated_pages"`
	Order          [][2]string         `json:"round_order"`
	Unit           string              `json:"time_unit"`
	Engines        map[string]*results `json:"engines"`
}

type results struct {
	timings
	PageAndChart chartTimings `json:"page_and_chart"`
}

type timings struct {
	API       string                `json:"api"`
	FreshPath string                `json:"fresh_path"`
	Open      samples               `json:"open_and_index,omitempty"`
	Refresh   samples               `json:"initial_refresh,omitempty"`
	ToFirst   samples               `json:"fresh_to_first_page"`
	Pages     map[string]*pageTimes `json:"pages"`
}

type chartTimings struct {
	timings
	Restart       samples `json:"restart_to_first_page"`
	FreshSequence samples `json:"fresh_sequence"`
	WarmSequence  samples `json:"warm_sequence"`
}

type pageTimes struct {
	First samples `json:"first_visit"`
	Warm  samples `json:"warm"`
}

// go run doesn't always embed a VCS revision. Identify the binary actually
// measured, including uncommitted changes in a shared working tree.
func executableHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func newReport(opt options, hash string, cases []scenario) report {
	r := report{
		Schema: 1, Started: time.Now().UTC(), Options: opt, LedgerHash: hash, Newest: newest,
		Period: usage.All, Sort: "time DESC (unique)", PageSize: stats.PageSize, Unit: "ns",
		Runtime: map[string]string{
			"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "clock": clockName,
			"logical_cpus": strconv.Itoa(runtime.NumCPU()), "gomaxprocs": strconv.Itoa(runtime.GOMAXPROCS(0)),
		},
		Engines: map[string]*results{
			relayouter: {timings: timings{
				API: "stats.Index.Read", Pages: make(map[string]*pageTimes),
				FreshPath: "stats.Open + Cache.Index + Index.Refresh + first Index.Read",
			}},
			magpie: {timings: timings{
				API: "usageapi.LedgerPageOf", Pages: make(map[string]*pageTimes),
				FreshPath: "first LedgerPageOf, including lazy setup and per-request provider.Hold, filememo.Hold, sessions.Ask",
			}},
		},
	}
	for _, key := range []string{"GOGC", "GOMEMLIMIT"} {
		if value := os.Getenv(key); value != "" {
			r.Runtime[key] = value
		}
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/yetone/magpie" {
				r.Magpie = dep.Version
				if dep.Replace != nil {
					r.Magpie += " => " + dep.Replace.Version
					if dep.Replace.Version == "" {
						r.Magpie += "(local)"
					}
				}
			}
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" || s.Key == "vcs.modified" {
				r.Runtime[s.Key] = s.Value
			}
		}
	}
	for _, engine := range r.Engines {
		engine.PageAndChart.timings = timings{API: engine.API, FreshPath: engine.FreshPath, Pages: make(map[string]*pageTimes)}
	}
	r.Engines[relayouter].PageAndChart.API += " + Index.ReadPlot (model, reuse visible plot for pagination)"
	r.Engines[relayouter].PageAndChart.FreshPath += " + first Index.ReadPlot"
	for _, c := range cases {
		r.Queries = append(r.Queries, c.query)
		for _, engine := range r.Engines {
			engine.Pages[c.Name] = &pageTimes{}
			engine.PageAndChart.Pages[c.Name] = &pageTimes{}
		}
	}
	return r
}

func (r *report) add(job task, t trial) {
	engine := r.Engines[job.Engine]
	result := &engine.timings
	if job.WithChart {
		chart := &engine.PageAndChart
		result = &chart.timings
		chart.Restart = append(chart.Restart, t.Restart)
		// Sum one entire pass before computing percentiles across passes.
		fresh := t.Open + t.Refresh
		warm := make(samples, job.Repeat)
		for i, ns := range t.First {
			fresh += ns
			for pass, elapsed := range t.Warm[i] {
				warm[pass] += elapsed
			}
		}
		chart.FreshSequence = append(chart.FreshSequence, fresh)
		chart.WarmSequence = append(chart.WarmSequence, warm...)
	}
	if job.Engine == relayouter {
		result.Open = append(result.Open, t.Open)
		result.Refresh = append(result.Refresh, t.Refresh)
	}
	result.ToFirst = append(result.ToFirst, t.timeToFirst())
	for i, c := range r.Queries {
		p := result.Pages[c.Name]
		p.First = append(p.First, t.First[i])
		p.Warm = append(p.Warm, t.Warm[i]...)
	}
}

// Raw samples stay in round/pass order. Percentiles use nearest rank.
type samples []int64

func (s samples) MarshalJSON() ([]byte, error) {
	ordered := slices.Clone(s)
	slices.Sort(ordered)
	var sum float64
	for _, ns := range ordered {
		sum += float64(ns)
	}
	n := len(s)
	return json.Marshal(struct {
		N    int     `json:"n"`
		Min  int64   `json:"min"`
		Mean float64 `json:"mean"`
		P50  int64   `json:"p50"`
		P95  int64   `json:"p95"`
		Max  int64   `json:"max"`
		Raw  []int64 `json:"raw"`
	}{
		N: n, Min: ordered[0], Mean: sum / float64(n), P50: ordered[(n-1)/2],
		P95: ordered[int(math.Ceil(.95*float64(n)))-1], Max: ordered[n-1], Raw: s,
	})
}
