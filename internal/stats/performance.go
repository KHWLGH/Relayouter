package stats

import (
	"math"
	"slices"

	"github.com/yetone/magpie/internal/usage"
)

// Magpie's speed_rank.go uses logarithmic 2% bins and the exact value
// for a single reply. Merge counts across hours, never hourly medians.
// Decode and Floor determine which observations qualify before projection.
type rateCounts struct {
	Count  int
	Single float64     `json:",omitempty"`
	Bins   map[int]int `json:",omitempty"`
}

var rateStep = math.Log(1.02)

func rateBucket(value float64) int {
	return max(-400, int(math.Floor(math.Log(value)/rateStep)))
}

func (r *rateCounts) bins() map[int]int {
	if r.Bins == nil {
		r.Bins = make(map[int]int)
		if r.Count == 1 {
			r.Bins[rateBucket(r.Single)] = 1
			r.Single = 0
		}
	}
	return r.Bins
}

func (r *rateCounts) add(value float64) {
	if value <= 0 {
		return
	}
	if r.Count == 0 {
		r.Single = value
	} else {
		r.bins()[rateBucket(value)]++
	}
	r.Count++
}

func (r *rateCounts) merge(other rateCounts) {
	if other.Count <= 1 {
		r.add(other.Single)
		return
	}
	dst := r.bins()
	for b, n := range other.Bins {
		dst[b] += n
	}
	r.Count += other.Count
}

func (r rateCounts) median() float64 {
	if r.Count <= 1 {
		return r.Single
	}
	keys := make([]int, 0, len(r.Bins))
	for key := range r.Bins {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	lo, hi := (r.Count-1)/2, r.Count/2
	var sum float64
	for _, b := range keys {
		n := r.Bins[b]
		if lo >= 0 && lo < n {
			sum = math.Exp((float64(b) + .5) * rateStep)
		}
		if hi < n {
			return (sum + math.Exp((float64(b)+.5)*rateStep)) / 2
		}
		lo -= n
		hi -= n
	}
	return 0
}

// Use the same set of measured, answered requests as Magpie's mean TTFT.
// The nearest-rank percentile is computed once per publication.
func p95(times []int64) int64 {
	if len(times) == 0 {
		return 0
	}
	slices.Sort(times)
	return times[(95*len(times)-1)/100]
}

// A handoff can carry billed output. Its response timing is counted only
// when the upstream request answered, as in usage.Totals.addRow.
func (r *Request) timed() bool {
	if r.TTFT <= 0 {
		return false
	}
	switch r.Status {
	case "限流", "失败", "取消", "拒绝":
		return false
	case "转交":
		return !r.FailedTry && r.Code != usage.StatusCanceled
	}
	return true
}

func (b *report) performance(r *Request) {
	measured := r.timed()
	if measured {
		b.total.latencies = append(b.total.latencies, r.TTFT)
	}
	for _, group := range []*aggregate{b.providers[dimension{id: r.Provider}], b.agents[dimension{id: r.Agent}]} {
		if measured {
			group.latencies = append(group.latencies, r.TTFT)
		}
		if len(group.recent) < 60 {
			code := r.Code
			switch r.Status {
			case "转交":
				code = -1
			case "取消":
				code = -2
			case "失败":
				if code < 400 {
					code = -3
				}
			}
			group.recent = append(group.recent, code)
		}
	}
	if r.UpstreamKey == "" {
		return
	}
	if b.page.Keys == nil {
		b.page.Keys = map[string]KeyUse{}
	}
	use := b.page.Keys[r.UpstreamKey]
	if r.Status != "转交" {
		use.Calls++
	}
	use.Tokens += r.Input + r.Output + r.Read + r.Write
	if r.Priced {
		use.Cost += r.Cost
	}
	b.page.Keys[r.UpstreamKey] = use
}
