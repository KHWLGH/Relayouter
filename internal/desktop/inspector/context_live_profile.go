package inspector

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
)

// The GUI's context aggregator is private. Keep its 7906/7922 scoring rules
// here for the agents being rebuilt while their routes are still in memory.
type contextProfile struct {
	ContextAgent
	sizes, bases, growth, mcp []int
	parts, models, clients    map[string]int
	cached, counted           int
	fill                      map[string]float64
}

func newContextProfile(agent string) *contextProfile {
	return &contextProfile{
		ContextAgent: ContextAgent{Agent: agent},
		parts:        map[string]int{}, models: map[string]int{}, clients: map[string]int{},
		fill: map[string]float64{},
	}
}

func contextWindowSize(window int) int {
	if window <= 0 {
		return 200000
	}
	return window
}

func (a *contextProfile) add(r *contextRow, model string) {
	p := r.prompt
	a.Requests++
	a.sizes = append(a.sizes, p.Tokens)
	a.mcp = append(a.mcp, r.mcp)
	base := 0
	for _, part := range p.Parts {
		a.parts[part.Kind] += part.Tokens
		switch part.Kind {
		case gateway.PartSystem, gateway.PartTools, gateway.PartSkills, gateway.PartMemory:
			base += part.Tokens
		}
	}
	a.bases = append(a.bases, base)
	if p.Counted && !r.point.CacheUnknown {
		a.counted += p.Tokens
		a.cached += min(r.point.Cache, p.Tokens)
	}
	a.models[model]++
	a.Window = max(a.Window, contextWindowSize(p.Window))
	if r.point.Time.After(a.LatestTime) {
		a.LatestTime, a.LatestID = r.point.Time, r.point.ID
	}
}

func (a *contextProfile) addPoint(s *ContextSession, r *contextRow, model string) {
	p := r.point
	if n := len(s.Points); n > 0 {
		prev := s.Points[n-1].Tokens
		if prev >= 20000 && p.Tokens < prev*6/10 {
			s.Compacts++
			a.Compacts++
		} else if p.Tokens > prev {
			a.growth = append(a.growth, p.Tokens-prev)
		}
	}
	s.Points = append(s.Points, p)
	s.Requests++
	s.Peak = max(s.Peak, p.Tokens)
	s.Window = max(s.Window, contextWindowSize(p.Window))
	s.Last, s.LatestID, s.Latest, s.Model = p.Time, p.ID, r.prompt, model
	if p.Window > 0 {
		if f := float64(p.Tokens) / float64(p.Window); f <= 1.1 {
			a.fill[s.Key] = max(a.fill[s.Key], min(f, 1))
		}
	}
	if s.Requests > 1 {
		a.PeakFill = max(a.PeakFill, a.fill[s.Key])
	}
}

func (a *contextProfile) finish() ContextAgent {
	median := func(values []int) int {
		if len(values) == 0 {
			return 0
		}
		slices.Sort(values)
		return values[len(values)/2]
	}
	a.Median = median(a.sizes)
	a.P90 = a.sizes[len(a.sizes)*9/10]
	a.Baseline, a.Growth, a.MCP = median(a.bases), median(a.growth), median(a.mcp)
	if a.counted > 0 {
		a.Cache = float64(a.cached) / float64(a.counted)
	}
	total := 0
	for _, n := range a.parts {
		total += n
	}
	a.Shares = make(map[string]float64, len(a.parts))
	for kind, n := range a.parts {
		a.Shares[kind] = float64(n) / float64(max(1, total))
	}
	byFrequency := func(counts map[string]int) []string {
		return slices.SortedFunc(maps.Keys(counts), func(x, y string) int {
			return cmp.Or(counts[y]-counts[x], strings.Compare(x, y))
		})
	}
	a.Models = byFrequency(a.models)
	if len(a.Models) > 3 {
		a.Models = slices.Clone(a.Models[:3])
	}
	a.Clients = byFrequency(a.clients)
	a.score()
	return a.ContextAgent
}

func (a *contextProfile) score() {
	base := float64(a.Baseline) / float64(a.Window)
	growth := float64(a.Growth) / float64(a.Window)
	failures := float64(a.Errors) / float64(a.Calls)
	cache := 0.5
	if a.counted > 0 {
		cache = a.Cache / 0.9
	}
	score := func(key string, ratio, most float64) {
		points := math.Round(min(1, max(0, ratio)) * most)
		a.Scores = append(a.Scores, ContextScore{Key: key, Points: points, Most: most})
		a.Score += int(points)
	}
	score("cache", cache, 35)
	score("lean", 1-(base-0.05)/0.25, 25)
	score("pace", 1-(growth-0.01)/0.05, 20)
	score("reliable", 1-failures/0.2, 20)
	tag := func(key, tone string, value float64) {
		a.Tags = append(a.Tags, ContextTag{Key: key, Tone: tone, Value: value})
	}
	if a.counted > 0 {
		switch {
		case a.Cache >= 0.8:
			tag("cache-friendly", "good", a.Cache)
		case a.Cache < 0.4 && a.Requests >= 5:
			tag("cache-misses", "warn", a.Cache)
		}
	}
	switch {
	case base <= 0.06:
		tag("lean", "good", float64(a.Baseline))
	case base >= 0.2:
		tag("heavy-start", "warn", float64(a.Baseline))
	}
	if a.MCP >= 5000 && float64(a.MCP) >= 0.3*float64(a.Baseline) {
		tag("mcp-heavy", "info", float64(a.MCP))
	}
	if share := a.Shares[gateway.PartResults]; share >= 0.3 {
		tag("tool-heavy", "info", share)
	}
	if share := a.Shares[gateway.PartFiles]; share >= 0.25 {
		tag("file-reader", "info", share)
	}
	if share := a.Shares[gateway.PartMemory]; share >= 0.1 {
		tag("memory-heavy", "info", share)
	}
	if growth >= 0.03 {
		tag("fills-fast", "warn", float64(a.Growth))
	}
	if a.PeakFill >= 0.85 {
		tag("near-full", "warn", a.PeakFill)
	}
	if a.Compacts > 0 {
		tag("compacts", "info", float64(a.Compacts))
	}
	switch {
	case a.Calls >= 20 && failures < 0.01:
		tag("steady", "good", failures)
	case a.Calls >= 5 && failures >= 0.1:
		tag("flaky", "warn", failures)
	}
}
