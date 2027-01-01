package desktop

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type commandFinder struct {
	scope   string
	term    string
	words   []string
	results []command
	near    []command
}

func newCommandFinder(term, scope string) *commandFinder {
	lower := strings.ToLower(term)
	words := commandWords(lower)
	return &commandFinder{term: lower, words: words, scope: scope, results: make([]command, 0, 32)}
}

func commandWords(lower string) []string {
	words := strings.Fields(strings.ReplaceAll(lower, "/", " "))
	if len(words) == 0 && lower != "" {
		return []string{lower}
	}
	return words
}

// Mark the original runes, since case folding can change the byte length.
// Adjacent and overlapping terms share a single highlighted span.
func commandSpans(label string, words []string) []ui.Span {
	if len(words) == 0 {
		return nil
	}
	runes := []rune(label)
	lower := []rune(strings.ToLower(label))
	hits := make([]bool, len(runes))
	found := false
	for _, word := range words {
		needle := []rune(word)
		if len(needle) == 0 {
			continue
		}
		for i := 0; i+len(needle) <= len(lower); i++ {
			if !slices.Equal(lower[i:i+len(needle)], needle) {
				continue
			}
			found = true
			for j := range needle {
				hits[i+j] = true
			}
		}
	}
	if !found {
		return nil
	}
	var spans []ui.Span
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) && hits[i] == hits[j] {
			j++
		}
		part := ui.Span{Text: string(runes[i:j])}
		if hits[i] {
			part.Weight, part.Color = 650, widgets.Ink
			part.Background, part.Radius = widgets.Paper.Mix(widgets.Ink, .15), 3
			part.PaddingX, part.PaddingY = 3, 2
		}
		spans = append(spans, part)
		i = j
	}
	return spans
}

func commandLabel(c *ui.Context, label string, words []string, size float32, tone ui.Color) ui.Element {
	if spans := commandSpans(label, words); len(spans) > 0 {
		return ui.RichText(c, spans...).Font(c.Theme().Font).FontSize(size).TextColor(tone).SingleLine()
	}
	return widgets.RawLabel(c, label, size, tone)
}

// Only translate application-owned commands. Files, account names and
// session titles can be identical to a UI label. Keep the original wording
// searchable too, e.g. when following a Chinese guide in another locale.
func (f *commandFinder) builtin(cmd command, fields ...string) {
	if i18n.Lang() != "zh" {
		fields = append(fields, cmd.title, cmd.note)
		cmd.title = i18n.T(cmd.title)
		if parent, child, ok := strings.Cut(cmd.note, " → "); ok {
			cmd.note = i18n.T(parent) + " → " + i18n.T(child)
		} else {
			cmd.note = i18n.T(cmd.note)
		}
	}
	f.add(cmd, fields...)
}

func (f *commandFinder) includes(scope string) bool {
	return f.scope == "" || f.scope == scope
}

func (f *commandFinder) contains(label string) bool {
	return strings.Contains(f.term, label) || strings.Contains(f.term, strings.ToLower(i18n.T(label)))
}

func (f *commandFinder) addField(cmd command, terms, parentID string) {
	if i18n.Lang() != "zh" {
		terms += " " + cmd.title
		cmd.title = i18n.T(cmd.title)
	}
	f.addChild(cmd, terms, parentID)
}

// Require a match on the child itself. A provider name by itself should
// open the provider without also returning its entire model catalog.
func (f *commandFinder) addChild(cmd command, terms, parentID string) {
	if f.term == "" {
		return
	}
	text := strings.ToLower(cmd.title + " " + terms)
	for _, word := range f.words {
		if strings.Contains(text, word) {
			f.add(cmd, terms, parentID)
			return
		}
	}
}

func (f *commandFinder) add(cmd command, fields ...string) {
	if f.term == "" {
		f.results = append(f.results, cmd)
		return
	}
	title := strings.ToLower(cmd.title)
	if title == f.term {
		cmd.rank = 100
	} else if strings.HasPrefix(title, f.term) {
		cmd.rank = 85
	} else if strings.Contains(title, f.term) {
		cmd.rank = 75
	} else {
		details := strings.ToLower(cmd.note + " " + strings.Join(fields, " "))
		for _, word := range f.words {
			if strings.Contains(title, word) {
				cmd.rank += 40
			} else if strings.Contains(details, word) {
				cmd.rank += 10
			} else {
				if len(f.words) == 1 && len(f.results) == 0 && len(f.term) >= 5 && closeTitle(f.term, title) {
					cmd.note = i18n.T("近似匹配") + " " + cmd.note
					f.near = append(f.near, cmd)
				}
				return
			}
		}
		cmd.rank /= len(f.words)
		for _, v := range fields {
			if strings.EqualFold(v, f.term) {
				cmd.rank = 90
				break
			}
		}
	}
	f.results = append(f.results, cmd)
}

// Allow a single typo in a name when there are no literal results.
// Skip short or numeric terms, where one character often changes the target.
func closeTitle(term, title string) bool {
	if len(title)+4 < len(term) || len(term)+4 < len(title) || strings.ContainsAny(term, "0123456789") {
		return false
	}
	a, b := []rune(term), []rune(title)
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) < 4 || len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(b) > len(a) {
		return slices.Equal(a[i:], b[i+1:])
	}
	if i == len(a) {
		return true
	}
	if i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] {
		return slices.Equal(a[i+2:], b[i+2:])
	}
	return slices.Equal(a[i+1:], b[i+1:])
}

// The session tab opts into local full-text search. Cancel both the timer
// and the in-flight reader when the query changes or the palette closes.
func (d *desktop) commandHits(term string) *history.SessionHits {
	if d.scope != "会话" || d.DisabledPages.Sessions || d.Books.Busy || d.Books.Stale || utf8.RuneCountInString(term) < 2 {
		term = ""
	}
	if term != d.hitTerm || term != "" && d.hitBook != d.Books.Data {
		core.DiscardData(&d.hits)
		d.hitTerm, d.hitBook = term, nil
		if term != "" {
			d.hitBook = d.Books.Data
			search := d.hitBook.CatalogSearch()
			typed := d.Options.TypedOnly
			core.LoadData(d.Runtime, &d.hits, false, func(ctx context.Context) (*history.SessionHits, error) {
				timer := time.NewTimer(300 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-timer.C:
					return search(ctx, term, typed)
				}
			})
		}
	}
	return d.hits.Data
}
