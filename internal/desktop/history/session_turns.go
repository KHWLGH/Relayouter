package history

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A run after the prompt may contain progress, tool calls and their results.
// As in Magpie, the last assistant text in that run remains the answer. The
// run may also start in the middle of a file, or have no answer yet.
type turnSteps struct {
	first, end, answer                 int
	progress, thinking, tools, context int
	open                               bool
}

func groupSteps(parts []sessions.Part) []turnSteps {
	var groups []turnSteps
	for i := 0; i < len(parts); {
		p := parts[i]
		if p.Role == "user" && spokenPart(p) {
			i++
			continue
		}
		g := turnSteps{first: i, answer: -1}
		for ; i < len(parts); i++ {
			p := parts[i]
			if p.Role == "user" && spokenPart(p) {
				break
			}
			switch {
			case p.Role == "assistant" && (p.Kind == "" || p.Kind == "text"):
				if g.answer >= 0 {
					g.progress++
				}
				g.answer = i
			case p.Kind == "thinking":
				g.thinking++
			case p.Kind == "tool_use" || p.Kind == "tool_result":
				g.tools++
			default:
				g.context++
			}
		}
		g.end = i
		if g.count() != 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

func (g *turnSteps) count() int {
	return g.progress + g.thinking + g.tools + g.context
}

func (g *turnSteps) detail() string {
	var parts []string
	for _, item := range []struct {
		name string
		n    int
	}{{"%d 条进度", g.progress}, {"%d 条思考", g.thinking}, {"%d 条工具消息", g.tools}, {"%d 条其他", g.context}} {
		if item.n > 0 {
			parts = append(parts, i18n.F(item.name, item.n))
		}
	}
	return strings.Join(parts, i18n.T("、"))
}

// The summary shares a virtual row with the first visible message. For
// incomplete replies, reserve a summary even when every step is hidden.
func (g *turnSteps) header() int {
	if g.open || g.answer < 0 {
		return g.first
	}
	return g.answer
}

func (r *transcriptList) stepsAt(part int) *turnSteps {
	n := sort.Search(len(r.groups), func(i int) bool { return r.groups[i].end > part })
	if n < len(r.groups) && r.groups[n].first <= part {
		return &r.groups[n]
	}
	return nil
}

func (r *transcriptList) rowOf(part int) int {
	if g := r.stepsAt(part); g != nil && !g.open {
		part = g.header()
	}
	return min(len(r.Rows)-1, sort.SearchInts(r.Rows, part))
}

// Store explicit changes independently for each reading mode. Moving a
// search hit only opens the currently matched group temporarily.
type turnKey struct {
	offset  int
	compact bool
}

func (r *transcriptList) turnKey(g *turnSteps) turnKey {
	return turnKey{r.Entry.From + g.first, r.saidOnly}
}

func (r *transcriptList) stepMatch(g *turnSteps) bool {
	return g.first <= r.Match && r.Match < g.end && g.answer != r.Match
}

func (r *transcriptList) groupOpen(g *turnSteps) bool {
	if r.stepMatch(g) && !r.matchFolded {
		return true
	}
	open := !r.saidOnly
	if r.toggled[r.turnKey(g)] {
		open = !open
	}
	return open
}

func (r *transcriptList) toggleSteps(g *turnSteps) {
	key := r.turnKey(g)
	if r.toggled == nil {
		r.toggled = make(map[turnKey]bool)
	}
	if g.open == r.saidOnly {
		delete(r.toggled, key)
	} else {
		r.toggled[key] = true
	}
	if r.stepMatch(g) {
		r.matchFolded = g.open
	}
	r.rebuildRows()
}

func (r *transcriptList) stepBar(c *ui.Context, g *turnSteps) {
	verb := "展开"
	if g.open {
		verb = "收起"
	}
	name := i18n.F(verb+"步骤 %d", r.Entry.From+g.first+1)
	title := i18n.F("%d 个步骤", g.count())
	detail := g.detail()
	tip := i18n.T(verb+"本轮步骤") + "\n" + detail
	if g.answer < 0 {
		detail = "本段暂无回复"
		tip += "\n" + i18n.T("当前片段还没有回复正文")
	}
	widgets.Row(c, 39).Children(func() {
		b := widgets.Action(c, name, func() { r.toggleSteps(g) }).FillWidth().Height(32).PaddingX(8).Gap(8)
		if !b.Hovered() {
			b.Background(widgets.Soft)
		}
		widgets.Tip(c, b, tip).Children(func() {
			treeIcon(c, g.open)
			widgets.Label(c, title, 13, widgets.Ink).FontWeight(600)
			widgets.Flex(widgets.Label(c, detail, 12, widgets.Body)).TextAlign(ui.End)
			if !g.open && r.stepMatch(g) {
				widgets.Label(c, "搜索命中", 12, widgets.Ink)
			}
		})
	})
}
