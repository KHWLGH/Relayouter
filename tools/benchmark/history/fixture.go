package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var newest = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

// Timestamps and route IDs are unique. The file runs oldest to newest.
func record(i, rows int) usage.Record {
	r := usage.Record{
		RouteID: int64(i + 1), Time: newest.Add(-time.Duration(rows-1-i) * 30 * time.Second),
		Agent:    [...]string{"codex", "claude", "pi"}[i%3],
		Provider: [...]string{"bench-a", "bench-b", "bench-c", "bench-d"}[i%4],
		Model:    [...]string{"demo-small", "demo-medium", "demo-large", "demo-fast", "demo-pro"}[i%5],
		Session:  fmt.Sprintf("session-%d", i%300),
		Status:   200, Tries: 1, Millis: int64(500 + i%2300), TTFT: int64(45 + i%120),
		Input: 128 + i%4096, Output: 32 + i%512, CacheRead: i % 1024, CacheWrite: i % 128,
	}
	switch {
	case i%19 == 0:
		r.Status, r.TTFT, r.Output = 502, 0, 0
	case i%23 == 0:
		r.Tries = 2
	}
	return r
}

const settingsJSON = `{"timeZone":"UTC","sessionReads":{"asked":true,"all":false},"noWSLAgents":true,"noAccountDiscovery":true,"noAutoUpdate":true,"noStats":true,"noUsageStats":true}`

const providersJSON = `{"providers":[
	{"id":"bench-a","name":"Bench A"},
	{"id":"bench-b","name":"Bench B"},
	{"id":"bench-c","name":"Bench C"},
	{"id":"bench-d","name":"Bench D"}
]}`

func writeFixture(dir string, rows int) (string, error) {
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".portable"), nil, 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(data, "settings.json"), []byte(settingsJSON), 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(data, "providers.json"), []byte(providersJSON), 0600); err != nil {
		return "", err
	}
	file, err := os.Create(filepath.Join(data, "usage.jsonl"))
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	out := bufio.NewWriterSize(io.MultiWriter(file, hash), 256<<10)
	enc := json.NewEncoder(out)
	for i := range rows {
		r := record(i, rows)
		if err := enc.Encode(&r); err != nil {
			file.Close()
			return "", err
		}
	}
	err = out.Flush()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), err
}

type query struct {
	Name              string `json:"name"`
	Offset            int    `json:"offset"`
	Provider          string `json:"provider,omitempty"`
	Model             string `json:"model,omitempty"`
	Failed            bool   `json:"failed,omitempty"`
	Total             int    `json:"total"`
	Tokens            int    `json:"tokens"`
	Returned          int    `json:"returned"`
	RowsSHA256        string `json:"rows_sha256"`
	ModelBucket       string `json:"model_bucket"`
	ModelPoints       int    `json:"model_points"`
	ModelSeriesSHA256 string `json:"model_series_sha256"`
}

// Only compare fields with the same meaning in both products.
type row struct {
	At, Route                  int64
	Agent, Provider, Model     string
	Status, Tries              int
	Input, Output, Read, Write int
	Millis, TTFT               int64
}

func recordRow(r *usage.Record) row {
	return row{
		At: r.Time.UnixNano(), Route: r.RouteID, Agent: r.Agent, Provider: r.Provider, Model: r.Model,
		Status: r.Status, Tries: r.Tries, Input: r.Input, Output: r.Output, Read: r.CacheRead,
		Write: r.CacheWrite, Millis: r.Millis, TTFT: r.TTFT,
	}
}

type scenario struct {
	query
	Want       []row
	WantModels modelSeries
}

func deepOffset(n int) int {
	return max(1, (n*4/5)/stats.PageSize) * stats.PageSize
}

// Derive the answer directly from the generator, independently of either
// ledger's parser, filters, index and pagination. Keep only the requested page.
func scenarios(rows int, now time.Time) []scenario {
	queries := []query{
		{Name: "first"},
		{Name: "deep", Offset: deepOffset(rows)},
		{Name: "provider", Provider: "bench-a"},
		{Name: "provider_model", Provider: "bench-a", Model: "demo-small"},
		{Name: "failed", Failed: true},
	}
	// The two filter cycles (4 and 5) coincide every 20 records, starting at 0.
	if matches := (rows-1)/20 + 1; matches > stats.PageSize {
		queries = append(queries, query{Name: "provider_model_deep", Provider: "bench-a", Model: "demo-small", Offset: deepOffset(matches)})
	}
	cases := make([]scenario, len(queries))
	// Record zero matches every filter. Both All timelines start on its UTC
	// day and switch to Monday-aligned weeks beyond 60 inclusive days.
	unit := "day"
	if !now.Before(record(0, rows).Time.Truncate(24*time.Hour).AddDate(0, 0, 60)) {
		unit = "week"
	}
	for i, q := range queries {
		cases[i].query = q
		cases[i].ModelBucket = unit
		cases[i].WantModels = make(modelSeries)
	}
	for i := rows - 1; i >= 0; i-- {
		r := record(i, rows)
		at := r.Time.Truncate(24 * time.Hour)
		if unit == "week" {
			at = at.AddDate(0, 0, -(int(at.Weekday())+6)%7)
		}
		key := modelKey(at, r.Model)
		tokens := r.Input + r.Output + r.CacheRead + r.CacheWrite
		for j := range cases {
			c := &cases[j]
			if c.Provider != "" && c.Provider != r.Provider || c.Model != "" && c.Model != r.Model {
				continue
			}
			// A 200 after a failed first try also matches the failed filter.
			if c.Failed && r.Status < 400 && r.Tries == 1 {
				continue
			}
			if c.Total >= c.Offset && len(c.Want) < stats.PageSize {
				c.Want = append(c.Want, recordRow(&r))
			}
			c.Total++
			c.Tokens += tokens
			point := c.WantModels[key]
			point.Calls++
			point.Tokens += tokens
			c.WantModels[key] = point
		}
	}
	for i := range cases {
		c := &cases[i]
		c.Returned = len(c.Want)
		b, _ := json.Marshal(c.Want) // only integers and strings
		c.RowsSHA256 = fmt.Sprintf("%x", sha256.Sum256(b))
		c.ModelPoints = len(c.WantModels)
		b, _ = json.Marshal(c.WantModels) // JSON object keys are sorted
		c.ModelSeriesSHA256 = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	return cases
}
