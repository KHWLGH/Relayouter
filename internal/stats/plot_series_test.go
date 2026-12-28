package stats

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestProjectionRanking(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	yesterday := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location())
	var rows []usage.Row
	for i := 0; i < 22; i++ {
		r := usage.Row{Record: usage.Record{Time: yesterday.Add(time.Duration(i)*time.Hour + time.Minute),
			Provider: "server", Agent: "codex", Model: "Auto", Served: "wordsmith", CallerKeyID: "a",
			Status: 200, Input: 200, Output: 1000 + i*123, Millis: 8000 + int64(i)*60, TTFT: 100 + int64(i)*40, UpBytes: 500 + i, DownBytes: 2000 + i,
		}, Priced: true, Cost: .125}
		if i%3 == 0 {
			r.CallerKeyID = ""
			r.Served = "scout"
		}
		if i%4 == 0 {
			r.Provider = "fast"
		}
		switch i {
		case 1:
			r.Served = ""
		case 2:
			r.TTFT, r.Millis = 0, 15000
			r.Source = "log"
		case 3:
			r.Status, r.ErrType = 500, usage.LoopErrType
		case 4:
			r.Millis, r.TTFT = 1000, 980
		case 5:
			r.HandedOn, r.Status = true, 503
		case 6:
			r.Priced, r.Cost = false, 0
		case 7:
			// A provider can answer before the gateway hands the call on.
			// The filtered SQL trend must retain that measured first token.
			r.HandedOn, r.TTFT = true, 1200
		}
		rows = append(rows, r)
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	custom, _ := usage.RangeOf(yesterday.Format(time.DateOnly), yesterday.Format(time.DateOnly))
	want := usage.Breakdown(rows, "agent")[0]
	if want.DecodeN < 10 || want.FloorN != 1 || want.Loops != 1 {
		t.Fatalf("bad samples: %d measured, %d floors, %d loops", want.DecodeN, want.FloorN, want.Loops)
	}
	for _, period := range []usage.Period{usage.All, usage.Week, custom} {
		p, err := x.Read(t.Context(), Query{Period: period})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []Metrics{p.Sum, p.Agents[0].Metrics} {
			if m.Timed != want.Timed || m.TTFT != want.MeanTTFT() || m.Measured != want.DecodeN || m.Estimated != want.FloorN || m.Loops != want.Loops ||
				m.UpBytes != want.UpBytes || m.DownBytes != want.DownBytes || math.Abs(m.TPS-want.Speed()) > 1e-8 || math.Abs(m.FloorTPS-want.Floor()) > 1e-8 {
				t.Fatalf("%v metrics %+v, official speed %f, floor %f", period, m, want.Speed(), want.Floor())
			}
		}
		summed := 0
		for _, g := range p.ModelsAt {
			if g.ID != "auto" || g.Answer == "" {
				t.Fatal("lost routing identity", g)
			}
			ranked, err := x.Read(t.Context(), Query{Period: period, Model: g.ID, Provider: g.Provider, Answer: g.Answer})
			if err != nil || ranked.Total == 0 || ranked.Selection.Calls != g.Calls || ranked.Selection.Tokens != g.Tokens {
				t.Fatal("router row mismatch", g, err)
			}
			summed += ranked.Total
		}
		if summed != len(rows) {
			t.Fatal("row counted more or less than once", summed)
		}
		for _, split := range []string{"", "model", "modelAt", "agent", "provider", "callerKey"} {
			spec := p.PlotSpec(false, 0, now)
			spec.Split = split
			plot, err := x.ReadPlot(t.Context(), spec)
			if err != nil {
				t.Fatal(err)
			}
			b := plot.Total
			if b.KeyUse != p.Selection || b.TTFT != want.MeanTTFT() || b.Timed != want.Timed || b.Measured != want.DecodeN || math.Abs(b.TPS-want.Speed()) > 1e-8 || b.Unpriced != 1 || b.UpBytes != want.UpBytes || b.DownBytes != want.DownBytes {
				t.Fatalf("%s %s inconsistent totals: %+v", period, split, b)
			}
			if split == "" {
				continue
			}
			count := 0
			for _, s := range plot.Series {
				q := Query{Period: period, Rank: s.Key}
				picked, err := x.Read(t.Context(), q)
				if err != nil || picked.Selection != s.Total.KeyUse || picked.Total == 0 {
					t.Fatal("pick", s.Key, err)
				}
				count += picked.Total
				if picked.PlotSpec(false, 0, now) != p.PlotSpec(false, 0, now) {
					t.Fatal("pick changed chart")
				}
				if split == "callerKey" && s.Key.ID == "" && picked.Total != 8 {
					t.Fatal("missing-key selection", picked.Total)
				}
				if split == "modelAt" && s.Key.Provider == "fast" && period == custom {
					for i, pt := range s.Points {
						if pt.Span != plot.Bins[i].Span {
							t.Fatal("day shifted")
						}
						q.Pick = pt.Span
						out := filepath.Join(t.TempDir(), "pick.csv")
						n, err := x.SaveCSV(t.Context(), q, out)
						if n != 1 || err != nil {
							t.Fatal("rank and time export", n, err)
						}
						break
					}
				}
			}
			if count != len(rows) {
				t.Fatal("groups not exhaustive", split, count)
			}
		}
	}
	// A text filter forces the direct SQL path. All rows match the term.
	for _, q := range []Query{{Model: "aUto" + usage.PickSep + "other", Provider: "server" + usage.PickSep + "fast", Agent: "codex"}, {Caller: usage.NoCallerKey}, {Through: true}, {Answer: "SCOUT"}, {Purpose: usage.PurposeOf("")}, {Provider: "fast", Account: "missing"}} {
		p := allRows(t, x, q)
		spec := p.PlotSpec(false, 0, now)
		spec.Split = "modelAt"
		h, err := x.ReadPlot(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		spec.Query.Search = strings.ToUpper("auto")
		f, err := x.ReadPlot(t.Context(), spec)
		if err != nil || h.Total != f.Total || len(f.Series) != len(h.Series) || h.Total.KeyUse != p.Selection {
			t.Fatalf("hourly and raw disagree %+v: %+v vs %+v, %v", q, h.Total, f, err)
		}
	}
}
