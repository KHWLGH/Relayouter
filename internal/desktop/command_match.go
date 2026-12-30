package desktop

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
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
	words := strings.Fields(strings.ReplaceAll(lower, "/", " "))
	if len(words) == 0 && lower != "" {
		words = []string{lower}
	}
	return &commandFinder{term: lower, words: words, scope: scope, results: make([]command, 0, 32)}
}

func (f *commandFinder) includes(scope string) bool {
	return f.scope == "" || f.scope == scope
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
					cmd.note = "近似 · " + cmd.note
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
	if d.scope != "会话" || d.DisabledPages.Sessions || utf8.RuneCountInString(term) < 2 {
		term = ""
	}
	if term != d.hitTerm {
		core.DiscardData(&d.hits)
		d.hitTerm = term
		if term != "" {
			typed := d.Options.TypedOnly
			core.LoadData(d.Runtime, &d.hits, false, func(ctx context.Context) (*history.SessionHits, error) {
				timer := time.NewTimer(300 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-timer.C:
					return history.FindSessions(ctx, term, "", typed)
				}
			})
		}
	}
	return d.hits.Data
}
