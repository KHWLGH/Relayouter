package history

import (
	"slices"
	"strings"
)

// Only keep offsets and explicit fold choices. Do not retain a transcript,
// snippets, a search phrase or MyGo objects after the reader switches.
type readerPosition struct {
	location sessionLocation
	offset   int
	toggles  []turnKey
}

type readerPositions []readerPosition

const maxReaderPositions = 24

func (d *Browser) forgetPosition(location sessionLocation) {
	d.readerPositions = slices.DeleteFunc(d.readerPositions, func(p readerPosition) bool { return p.location == location })
}

func (d *Browser) rememberReader() {
	r := &d.ReaderList
	// A search may have jumped straight to a later page. Reopening always
	// reads the first page and should not override an explicit search.
	if r.Entry == nil || r.Entry.From != 0 || r.search != "" {
		return
	}
	first, _ := r.List.Visible()
	if first < 0 || first >= len(r.Rows) {
		return
	}
	p := readerPosition{
		location: sessionLocation{r.Entry.ID, strings.Clone(r.sub)},
		offset:   r.Rows[first],
	}
	d.forgetPosition(p.location)
	// Prefer the folds nearest the visible messages in a very long session.
	if len(r.toggled) != 0 {
		for _, g := range r.groups {
			for _, compact := range []bool{true, false} {
				key := turnKey{g.first, compact}
				if r.toggled[key] {
					p.toggles = append(p.toggles, key)
				}
			}
		}
		const limit = 64
		if len(p.toggles) > limit {
			pivot := 0
			for pivot < len(p.toggles) && p.toggles[pivot].offset < p.offset {
				pivot++
			}
			start := max(0, min(pivot-limit/2, len(p.toggles)-limit))
			p.toggles = slices.Clone(p.toggles[start : start+limit])
		}
	}
	if p.offset == 0 && len(p.toggles) == 0 {
		return
	}
	if len(d.readerPositions) >= maxReaderPositions {
		d.readerPositions = slices.Delete(d.readerPositions, 0, 1)
	}
	d.readerPositions = append(d.readerPositions, p)
}

func (d *Browser) restoreReader(t *Transcript) int {
	if t.From != 0 {
		return 0
	}
	location := sessionLocation{t.ID, d.SessionSub}
	for _, p := range d.readerPositions {
		if p.location != location {
			continue
		}
		if len(p.toggles) > 0 {
			d.ReaderList.toggled = make(map[turnKey]bool, len(p.toggles))
			for _, key := range p.toggles {
				d.ReaderList.toggled[key] = true
			}
		}
		if p.offset < len(t.Parts) {
			return p.offset
		}
		break
	}
	return 0
}
