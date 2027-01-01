package connections

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func effortSummary(to map[string]string) string {
	var levels []string
	for _, from := range provider.MemberEfforts {
		if dest := to[from]; dest != "" && dest != from {
			levels = append(levels, from+" → "+dest)
		}
	}
	return strings.Join(levels, "、")
}

type effortMember struct {
	ref, fixed string
	nested     bool
}

func (e *groupEditor) editEfforts(d *Manager, parent *core.Sheet) {
	refs := distinctRefs(e.refs())
	before := e.group
	d.Host.Prepare("成员推理强度", func(ctx context.Context) (*core.Sheet, error) {
		defer filememo.Hold()()
		defer provider.Hold()()
		return effortMappingSheet(ctx, refs, before, func(next provider.Group) {
			e.group.EffortMaps, e.group.GroupEfforts = next.EffortMaps, next.GroupEfforts
			d.Host.PromptSheet(parent)
		})
	})
}

// Magpie resolves IDs such as "local/model:high" against the real catalog.
// A level suffix can be part of the model name, not necessarily an override.
func effortMappingSheet(ctx context.Context, refs []string, before provider.Group, apply func(provider.Group)) (*core.Sheet, error) {
	if len(refs) == 0 {
		return nil, core.ErrChanged
	}
	var options []widgets.NamedValue
	entries := make(map[string]effortMember, len(refs))
	for i, id := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref, _ := provider.MemberFast(strings.TrimSpace(id))
		ref = provider.CanonicalRef(ref)
		_, fixed := provider.MemberEffort(ref)
		key := strconv.Itoa(i + 1)
		entries[key] = effortMember{ref, fixed, provider.IsGroupRef(ref)}
		name, acct := provider.MemberAccount(id)
		if acct != "" {
			name += " · 已指定账号"
		}
		options = append(options, widgets.NamedValue{Value: key, Name: fmt.Sprintf("%02d  %s", i+1, name)})
	}
	active := options[0].Value
	g := before
	dirty := func() bool {
		return !reflect.DeepEqual(g.EffortMaps, before.EffortMaps) || !maps.Equal(g.GroupEfforts, before.GroupEfforts)
	}
	return &core.Sheet{Title: "成员推理强度", Submit: "应用到草稿", Width: 510, Back: true, Dirty: dirty, SubmitLocal: func() { apply(g) }, Body: func(c *ui.Context) {
		widgets.PickValue(c, "推理成员", "model", widgets.NameOf(options, active), active, options, func(id string) { active = id }).FillWidth()
		entry := entries[active]
		ref := entry.ref
		c = c.Key(active)
		switch {
		case entry.fixed != "":
			widgets.FormSection(c, "成员已指定推理强度", "成员 ID 中已指定 "+entry.fixed+"。如需按请求映射，请在「批量输入」中移除强度后缀。")
		case entry.nested:
			widgets.FormSection(c, "嵌套路由组", "可以让子组自行决定推理强度，也可以向它发送固定档位。")
			choices := append([]widgets.NamedValue{{Name: "跟随子组"}}, widgets.Values(provider.MemberEfforts)...)
			widgets.SelectValue(c, "子组推理强度", g.GroupEffort(ref), choices, func(level string) { g.SetGroupEffort(ref, level) }).FillWidth()
		default:
			providerHint(c, "为不同模型调整相同请求的推理强度。未修改的档位跟随请求，模型不支持的档位由 Magpie 适配。")
			to := g.MemberEffortMap(ref)
			widgets.Row(c, 42).Gap(10).Children(func() {
				widgets.Label(c, "请求档位", 13, widgets.Body).Width(78)
				widgets.Flex(widgets.Label(c, "发送档位", 13, widgets.Body))
				widgets.Button(c, "重置此成员", false, func() { g.SetMemberEffortMap(ref, nil) }).Disabled(len(to) == 0)
			})
			for _, from := range provider.MemberEfforts {
				choices := []widgets.NamedValue{{Name: "跟随请求"}}
				for _, level := range provider.MemberEfforts {
					if level != from {
						choices = append(choices, widgets.NamedValue{Name: level, Value: level})
					}
				}
				widgets.Row(c.Key(from), 42).Gap(10).Children(func() {
					color := widgets.Body
					if to[from] != "" {
						color = widgets.Ink
					}
					widgets.Label(c, from, 14, color).Font(widgets.Tokens.Font.Mo).Width(78)
					widgets.Flex(widgets.SelectValue(c, "映射 "+from, to[from], choices, func(level string) {
						next := maps.Clone(g.MemberEffortMap(ref))
						if next == nil {
							next = map[string]string{}
						}
						next[from] = level
						g.SetMemberEffortMap(ref, next)
					}))
				})
				widgets.Rule(c)
			}
			if note := effortSummary(to); note != "" {
				widgets.FormSection(c, "当前映射", note)
			}
		}
		providerHint(c, "切换成员会保留本页修改。应用到草稿后，保存路由组才会生效。")
	}}, nil
}

func (e *groupEditor) effortLabel() string {
	n := 0
	for _, id := range e.refs() {
		if e.group.GroupEffort(id) != "" || len(e.group.MemberEffortMap(id)) > 0 {
			n++
		}
	}
	if n == 0 {
		return "按成员调整档位"
	}
	return fmt.Sprintf("已设置 %d 个成员", n)
}
