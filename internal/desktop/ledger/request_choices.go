package ledger

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type requestChoices struct {
	devices, labels []widgets.NamedValue
	bySession       map[string][]string
	labelIssue      string
}

func (d *Explorer) LoadRequestChoices(force bool) {
	core.LoadData(d.Runtime, &d.requestChoices, force, func(ctx context.Context) (*requestChoices, error) {
		bySession, err := stats.RequestLabels()
		out := &requestChoices{bySession: bySession, labelIssue: core.ErrorText(err)}
		seen := map[string]bool{}
		for _, labels := range bySession {
			for _, name := range labels {
				if !seen[name] {
					seen[name] = true
					out.labels = append(out.labels, widgets.NamedValue{Value: name, Name: name})
				}
			}
		}
		names := usage.ComputerNames()
		count := make(map[string]int)
		for _, name := range names {
			count[name]++
		}
		for id, name := range names {
			key := stats.SessionID("computer", id)
			if name == "" || name == id {
				name = "设备 " + widgets.OpaqueName(key)
			} else if count[name] > 1 {
				name += " · " + widgets.OpaqueName(key)
			}
			out.devices = append(out.devices, widgets.NamedValue{Value: key, Name: name})
		}
		byName := func(a, b widgets.NamedValue) int { return strings.Compare(a.Name, b.Name) }
		slices.SortFunc(out.devices, byName)
		slices.SortFunc(out.labels, byName)
		return out, ctx.Err()
	})
}

func (d *Explorer) deviceAndLabelFilters(c *ui.Context, q *stats.Query) {
	devices := []widgets.NamedValue{{Name: "所有设备"}, {Value: usage.ThisComputer, Name: "本机"}, {Value: usage.OtherComputers, Name: "其他设备"}}
	tags := []widgets.NamedValue{{Name: "所有会话"}}
	if choices := d.requestChoices.Data; choices != nil {
		devices = append(devices, choices.devices...)
		tags = append(tags, choices.labels...)
		if choices.labelIssue != "" {
			widgets.Paragraph(c, choices.labelIssue)
		}
	}
	if id := q.Computer; id != "" && widgets.NameOf(devices, id) == id {
		devices = append(devices, widgets.NamedValue{Value: id, Name: "设备 " + widgets.OpaqueName(id)})
	}
	widgets.NamedChoice(c, "设备", &q.Computer, devices)
	if q.Label != "" && !slices.ContainsFunc(tags, func(t widgets.NamedValue) bool { return t.Value == q.Label }) {
		tags = append(tags, widgets.NamedValue{Value: q.Label, Name: q.Label})
	}
	if len(tags) > 1 {
		widgets.NamedChoice(c, "会话标签", &q.Label, tags)
	}
}

// Deleted and rotated keys still own historical rows. Their display
// fallback is derived from the public grouping ID, never the credential.
func (d *Explorer) callerChoices(history []stats.Group, selected string) []widgets.NamedValue {
	live := d.KeyChoices.Data
	if live == nil && len(history) == 0 && selected == "" {
		return nil
	}
	var out []widgets.NamedValue
	if live != nil {
		out = slices.Clone(*live)
	} else {
		out = []widgets.NamedValue{{Name: "所有网关密钥"}, {Value: usage.NoCallerKey, Name: "无网关密钥"}}
	}
	known := make(map[string]bool, len(out))
	for _, key := range out {
		known[key.Value] = true
	}
	add := func(id string) {
		if id != "" && !known[id] {
			known[id] = true
			out = append(out, widgets.NamedValue{Value: id, Name: "历史密钥 · " + widgets.OpaqueName(id)})
		}
	}
	for _, g := range history {
		add(g.ID)
	}
	add(selected)
	return out
}

func (d *Explorer) requestOrigin(c *ui.Context, r stats.Request) {
	options := d.requestChoices.Data
	if r.Computer != "" {
		name := r.Computer
		if options != nil {
			name = widgets.NameOf(options.devices, r.Computer)
		}
		if name == r.Computer {
			name = "设备 " + widgets.OpaqueName(r.Computer)
		}
		widgets.LinkRow(c, "来源设备", name, func() {
			q := d.Query.TimeRange()
			q.Computer = r.Computer
			d.Host.Requests(q)
		})
	}
	if options == nil || r.Session == "" {
		return
	}
	names := options.bySession[widgets.Fallback(r.LabelSession, r.Session)]
	pick := func(name string) {
		q := d.Query.TimeRange()
		q.Label = name
		d.Host.Requests(q)
	}
	if len(names) == 1 {
		widgets.LinkRow(c, "会话标签", names[0], func() { pick(names[0]) })
	} else if len(names) > 1 {
		widgets.Row(c, 46).PaddingX(6).Gap(12).Children(func() {
			widgets.Label(c, "会话标签", 14, widgets.Ink).Width(144)
			widgets.Flex(widgets.PickValue(c, "按会话标签筛选", "switch", strings.Join(names, "、"), "", widgets.Values(names), pick))
		})
		widgets.Rule(c)
	}
}
