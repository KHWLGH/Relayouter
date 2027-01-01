package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Let benchmark run its actual isolated workers when the executable is a test.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "worker" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestHistoryWorkloads(t *testing.T) {
	if testing.Short() {
		t.Skip("runs both engines in isolated subprocesses")
	}
	r, err := benchmark(options{Rows: stats.PageSize + 1, Rounds: 1, Warmup: 1, Repeat: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Queries) != 5 || r.Queries[1].Returned != 1 {
		t.Fatalf("unexpected minimum fixture pages: %+v", r.Queries)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Schema  int
		Engines map[string]struct {
			Pages map[string]json.RawMessage
			Fresh struct{ N int } `json:"fresh_to_first_page"`
			Chart struct {
				Pages    map[string]json.RawMessage
				Fresh    struct{ N int } `json:"fresh_to_first_page"`
				Restart  struct{ N int } `json:"restart_to_first_page"`
				Sequence struct{ N int } `json:"fresh_sequence"`
				Warm     struct{ N int } `json:"warm_sequence"`
			} `json:"page_and_chart"`
		}
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{relayouter, magpie} {
		e := out.Engines[name]
		c := e.Chart
		if out.Schema != 1 || len(e.Pages) != 5 || len(c.Pages) != 5 || e.Fresh.N != 1 ||
			c.Fresh.N != 1 || c.Restart.N != 1 || c.Sequence.N != 1 || c.Warm.N != 2 {
			t.Errorf("unexpected report for %s: %s", name, data)
		}
	}
}

func TestModelValidation(t *testing.T) {
	c := scenario{
		query:      query{ModelBucket: "week", ModelPoints: 2},
		WantModels: modelSeries{"0/a": {1, 100}, "0/b": {2, 300}},
	}
	got := modelSeries{}
	for _, p := range []struct {
		id            string
		calls, tokens int
	}{{"b", 2, 300}, {"padding", 0, 0}, {"a", 1, 100}} {
		if err := got.put(time.Unix(0, 0), p.id, p.calls, p.tokens); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.checkModels("week", got); err != nil {
		t.Fatal(err)
	}
	if err := got.put(time.Unix(0, 0), "a", 1, 100); err == nil {
		t.Fatal("accepted duplicate point")
	}
	if err := c.checkModels("day", got); err == nil {
		t.Fatal("accepted wrong bucket size")
	}
	for _, wrong := range []modelSeries{
		{"1/a": {1, 100}, "0/b": {2, 300}},
		{"0/x": {1, 100}, "0/b": {2, 300}},
		{"0/a": {2, 100}, "0/b": {1, 300}},
		{"0/a": {1, 300}, "0/b": {2, 100}},
		{"0/a": {3, 400}},
	} {
		if err := c.checkModels("week", wrong); err == nil {
			t.Errorf("accepted mismatched model series with matching totals: %v", wrong)
		}
	}
}

func TestFixtureChart(t *testing.T) {
	cases := scenarios(100000, newest.AddDate(0, 0, 90))
	if len(cases) != 6 {
		t.Fatalf("got %d scenarios", len(cases))
	}
	for i, n := range []int{26, 26, 25, 5, 25, 5} {
		c := cases[i]
		if c.ModelBucket != "week" || c.ModelPoints != n {
			t.Errorf("%s has %s/%d, want week/%d", c.Name, c.ModelBucket, c.ModelPoints, n)
		}
	}
	if cases[0].ModelSeriesSHA256 != cases[1].ModelSeriesSHA256 || cases[3].ModelSeriesSHA256 != cases[5].ModelSeriesSHA256 {
		t.Error("pagination changed a model series")
	}
	if c := scenarios(101, newest)[0]; c.ModelBucket != "day" || c.ModelPoints != 6 {
		t.Errorf("got %s/%d, want day/6", c.ModelBucket, c.ModelPoints)
	}
}

func TestSequenceSamples(t *testing.T) {
	cases := scenarios(101, newest)[:2]
	r := newReport(options{}, "", cases)
	job := task{Engine: relayouter, WithChart: true, Repeat: 3, Cases: cases}
	r.add(job, trial{
		Open: 1, Refresh: 2, Restart: 8,
		First: []int64{4, 5},
		Warm:  [][]int64{{1, 2, 100}, {50, 2, 1}},
	})
	c := r.Engines[relayouter].PageAndChart
	if !slices.Equal(c.ToFirst, samples{7}) || !slices.Equal(c.Restart, samples{8}) ||
		!slices.Equal(c.FreshSequence, samples{12}) || !slices.Equal(c.WarmSequence, samples{51, 4, 101}) {
		t.Fatalf("unexpected sequence totals: %+v", c)
	}
	if len(r.Engines[relayouter].ToFirst) != 0 {
		t.Error("chart samples leaked into the pagination workload")
	}
}
