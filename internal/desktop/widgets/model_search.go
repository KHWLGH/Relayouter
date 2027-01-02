package widgets

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Keep option indices stable. Callers use them to find the exact model in
// their field's catalog, including direct and gateway variants of one name.
type modelIndex struct {
	value, name, ref, details string
	score                     int
}

func indexModel(row ModelOption) modelIndex {
	ref := row.Key
	if strings.ContainsRune(ref, 0) { // scoped identity of a direct option
		ref = ""
	}
	return modelIndex{
		value:   strings.ToLower(row.Value),
		name:    strings.ToLower(row.Name),
		ref:     strings.ToLower(ref),
		details: strings.ToLower(strings.Join([]string{row.GroupName, row.Source, row.Badge, row.Keywords, row.Info}, "\n")),
	}
}

func (m modelIndex) match(q string) int {
	switch {
	case m.value == q || m.name == q || m.ref == q:
		return 100
	case strings.HasPrefix(m.value, q) || strings.HasPrefix(m.name, q) || strings.HasPrefix(m.ref, q):
		return 60
	case strings.Contains(m.value, q) || strings.Contains(m.name, q) || strings.Contains(m.ref, q):
		return 40
	case modelSubsequence(m.value, q) || modelSubsequence(m.ref, q):
		return 20
	case strings.Contains(m.details, q):
		return 10
	}
	return 0
}

// Match e.g. "gpt63" to "gpt-6.3". Consume whole runes so unrelated
// multibyte characters cannot match by sharing a UTF-8 byte.
func modelSubsequence(id, query string) bool {
	for _, r := range query {
		at := strings.IndexRune(id, r)
		if at < 0 {
			return false
		}
		_, n := utf8.DecodeRuneInString(id[at:])
		id = id[at+n:]
	}
	return true
}

func (m modelIndex) rank(q string, words []string) int {
	if s := m.match(q); s != 0 || len(words) <= 1 {
		return s
	}
	for _, word := range words {
		if m.match(word) == 0 {
			return 0
		}
	}
	return 5
}

func (p *ModelPicker) sortMatches() {
	seconds := func(i int) float64 {
		if s := p.Rows[i].ReplyTime; s > 0 {
			return s
		}
		return math.Inf(1)
	}
	slices.SortStableFunc(p.Visible, func(a, b int) int {
		if byScore := cmp.Compare(p.searchable[b].score, p.searchable[a].score); byScore != 0 {
			return byScore
		}
		return cmp.Compare(seconds(a), seconds(b))
	})
}

// A dated ID and the alias declared by this same source are one choice
// when browsing. Keep either exact ID searchable and preserve existing
// selections, stars and history. Never infer aliases from a display name.
func (p *ModelPicker) hiddenAliases(prefs *modelPreferences) map[int]bool {
	byValue := make(map[string]int, len(p.Rows))
	for i, row := range p.Rows {
		byValue[row.Value] = i
	}
	hidden := make(map[int]bool)
	for i, row := range p.Rows {
		j, ok := byValue[row.Alias]
		if !ok || row.Alias == "" || p.Rows[j].Alias != "" || row.Group != p.Rows[j].Group {
			continue
		}
		if row.Value == p.current || row.Alias != p.current && prefs.Favorites[row.Key] && !prefs.Favorites[p.Rows[j].Key] {
			hidden[j] = true
		} else {
			hidden[i] = true
		}
	}
	return hidden
}
