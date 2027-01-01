package stats

// A handful of recent filters covers switching panes and drilling down
// and back. Account for sparse series as well as the dense time axis.
const (
	maxPlots     = 6
	maxPlotBytes = 2 << 20
)

type plotEntry struct {
	plot  *RequestPlot
	bytes int
}

type plotCache struct {
	entries []plotEntry // least recently used first
	bytes   int
}

func plotBytes(plot *RequestPlot) int {
	q := plot.Spec.Query
	// Conservative estimates include headers, map slots and indirection.
	size := 1024 + cap(plot.Bins)*160 + cap(plot.Series)*256
	for _, s := range []string{string(q.Period), q.Model, q.Provider, q.Agent, q.Source, q.Answer,
		q.Outcome, q.Search, q.Session, q.Measure, q.Caller, q.UpstreamKey, q.Account, q.Computer,
		q.Label, q.labelMembers, q.Purpose, q.MCPServer, q.MCPTool, q.Rank.By, q.Rank.ID, q.Rank.Provider, plot.Spec.Split} {
		size += len(s)
	}
	for _, g := range plot.Series {
		size += len(g.Key.By) + len(g.Key.ID) + len(g.Key.Provider) + 256
		if len(g.Points) != 0 {
			// Even one point needs a whole map group. Its eight slots
			// each contain an int key and the full Bin value.
			size += max(1024, 256*len(g.Points))
		}
		if size > maxPlotBytes {
			break
		}
	}
	return size
}

func (c *plotCache) get(spec PlotSpec) *RequestPlot {
	for i, entry := range c.entries {
		if entry.plot.Spec == spec {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = entry
			return entry.plot
		}
	}
	return nil
}

func (x *Index) cachedPlot(spec PlotSpec, p *Page) *RequestPlot {
	// A rolling window can advance without a new ledger generation.
	if spec.Query.Period.Last() > 0 && spec.Bounds != (Span{p.From, p.Until}) {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.plots.get(spec)
}

func (x *Index) rememberPlot(plot *RequestPlot, p *Page) {
	if plot.Spec.Query.Period.Last() > 0 && plot.Spec.Bounds != (Span{p.From, p.Until}) {
		return
	}
	size := plotBytes(plot)
	if size > maxPlotBytes {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	c := &x.plots
	// Another reader may have populated this entry or moved to a newer
	// revision while we were grouping rows in our read transaction.
	if plot.Spec.Revision != x.generation || c.get(plot.Spec) != nil {
		return
	}
	for len(c.entries) >= maxPlots || c.bytes+size > maxPlotBytes {
		c.bytes -= c.entries[0].bytes
		copy(c.entries, c.entries[1:])
		c.entries[len(c.entries)-1] = plotEntry{}
		c.entries = c.entries[:len(c.entries)-1]
	}
	c.entries = append(c.entries, plotEntry{plot, size})
	c.bytes += size
}
