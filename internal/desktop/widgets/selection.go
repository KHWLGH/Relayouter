package widgets

import "slices"

// FilteredSelection keeps Shift ranges in display order. Replacing the
// source or changing either filter clears selection and the range anchor.
type FilteredSelection struct {
	snapshot any
	filter   [2]string
	checked  map[string]bool
	anchor   string
	order    []string
}

func (s *FilteredSelection) Bind(snapshot any, query, category string, count int, key func(int) string) {
	filter := [2]string{query, category}
	if s.checked == nil || s.snapshot != snapshot || s.filter != filter {
		*s = FilteredSelection{snapshot: snapshot, filter: filter, checked: make(map[string]bool)}
	}
	s.order = s.order[:0]
	for i := range count {
		s.order = append(s.order, key(i))
	}
}

func (s *FilteredSelection) Clear() bool {
	had := len(s.checked) > 0
	clear(s.checked)
	s.anchor = ""
	return had
}

func (s *FilteredSelection) Count() int         { return len(s.checked) }
func (s *FilteredSelection) Has(id string) bool { return s.checked[id] }

func (s *FilteredSelection) All() {
	s.Clear()
	for _, id := range s.order {
		s.checked[id] = true
	}
}

func (s *FilteredSelection) Pick(id string, on, span bool) {
	set := func(k string) {
		if on {
			s.checked[k] = true
		} else {
			delete(s.checked, k)
		}
	}
	if span && s.anchor != "" {
		a, b := slices.Index(s.order, s.anchor), slices.Index(s.order, id)
		if a >= 0 && b >= 0 {
			for _, k := range s.order[min(a, b) : max(a, b)+1] {
				set(k)
			}
			return
		}
	}
	set(id)
	s.anchor = id
}
