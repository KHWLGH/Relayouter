package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type counts struct{ Calls, Tokens int }
type modelSeries map[string]counts

func modelKey(at time.Time, model string) string {
	return strconv.FormatInt(at.Unix(), 10) + "/" + model
}

// Both APIs may pad a timeline with empty buckets. Preserve every nonempty
// (bucket, model) pair exactly once, regardless of iteration order.
func (s modelSeries) put(at time.Time, model string, calls, tokens int) error {
	if calls == 0 && tokens == 0 {
		return nil
	}
	key := modelKey(at, model)
	if at.Nanosecond() != 0 {
		return fmt.Errorf("unexpected fractional bucket start %s", at)
	}
	if _, exists := s[key]; exists {
		return fmt.Errorf("duplicate model point %s", key)
	}
	s[key] = counts{calls, tokens}
	return nil
}

func (c scenario) checkPlot(plot *stats.RequestPlot) error {
	if plot == nil {
		return fmt.Errorf("missing request plot")
	}
	got := make(modelSeries, c.ModelPoints)
	for _, series := range plot.Series {
		for pos, point := range series.Points {
			if pos < 0 || pos >= len(plot.Bins) {
				return fmt.Errorf("unexpected plot bucket index %d", pos)
			}
			if err := got.put(plot.Bins[pos].At, series.Key.ID, point.Calls, point.Tokens); err != nil {
				return err
			}
		}
	}
	return c.checkModels(plot.Unit, got)
}

func (c scenario) checkSeries(unit string, series []usage.SeriesPoint) error {
	got := make(modelSeries, c.ModelPoints)
	for _, point := range series {
		for id, part := range point.By["model"] {
			if err := got.put(point.Time, id, part.Calls, part.Tokens); err != nil {
				return err
			}
		}
	}
	return c.checkModels(unit, got)
}

func (c scenario) checkModels(unit string, got modelSeries) error {
	if unit != c.ModelBucket || len(got) != c.ModelPoints {
		return fmt.Errorf("got %d %s model points, want %d %s", len(got), unit, c.ModelPoints, c.ModelBucket)
	}
	for key, want := range c.WantModels {
		if got[key] != want {
			return fmt.Errorf("model point %s: got %+v, want %+v", key, got[key], want)
		}
	}
	return nil
}
