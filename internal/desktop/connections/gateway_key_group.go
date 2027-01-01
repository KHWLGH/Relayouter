package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A control character can never be an access.CleanGroup name.
const newGatewayGroup = "\n"

type gatewayGroup struct {
	choice, name string
	options      []widgets.NamedValue
}

func (d *Manager) gatewayGroup(current string) gatewayGroup {
	counts := map[string]int{}
	if g := d.Gate.Data; g != nil {
		for _, k := range g.Callers {
			if group := k.sharedGroup(); group != "" {
				counts[group]++
			}
		}
	}
	g := gatewayGroup{choice: current, options: []widgets.NamedValue{{Name: "不分组"}}}
	for _, group := range slices.Sorted(maps.Keys(counts)) {
		g.options = append(g.options, widgets.NamedValue{Value: group, Name: i18n.F("%s（%d 把）", group, counts[group])})
	}
	g.options = append(g.options, widgets.NamedValue{Value: newGatewayGroup, Name: "新建密钥组"})
	return g
}

func (g *gatewayGroup) view(c *ui.Context, current string) {
	widgets.NamedChoice(c, "密钥组", &g.choice, g.options)
	switch g.choice {
	case newGatewayGroup:
		widgets.Input(c, "密钥组名称", "最多 60 个字符", &g.name).Label(i18n.T("输入密钥组名称"))
		widgets.Paragraph(c, "新组沿用这把密钥的设置。")
	case "":
		if current != "" {
			widgets.Paragraph(c, "移出后保留当前设置，后续修改仅对这把密钥生效。")
		}
	default:
		widgets.Paragraph(c, "加入后沿用组内的限额、模型、账号、MCP 和请求设置。每把密钥单独统计用量。")
	}
}

// Recheck whether this is a join or a creation. A disappeared group
// must not silently become a new group with unrestricted defaults.
func (g gatewayGroup) resolve(keys []access.Key) (string, error) {
	if g.choice == "" {
		return "", nil
	}
	name := g.choice
	creating := name == newGatewayGroup
	if creating {
		name = strings.TrimSpace(g.name)
	}
	name, err := access.CleanGroup(name)
	if err != nil || name == "" {
		return "", fmt.Errorf("密钥组名称需为 1 至 %d 个字符，且不能包含控制字符", access.MaxGroupName)
	}
	exists := slices.ContainsFunc(keys, func(k access.Key) bool {
		return (Caller{Key: k}).sharedGroup() == name
	})
	if creating && exists {
		return "", errors.New("密钥组已存在，请在列表中选择")
	}
	if !creating && !exists {
		return "", core.ErrChanged
	}
	return name, nil
}

func (d *Manager) editGatewayGroup(k Caller) {
	group := d.gatewayGroup(k.Group)
	d.Host.PromptSheet(&core.Sheet{Title: "密钥组", Dirty: func() bool {
		return group.choice != k.Group
	}, Body: func(c *ui.Context) {
		k.formIdentity(c)
		group.view(c, k.Group)
	}, Apply: func(context.Context) (string, error) {
		if group.choice == k.Group {
			return "", nil
		}
		keys, err := access.List()
		if err != nil {
			return "", err
		}
		name, err := group.resolve(keys)
		if err != nil {
			return "", err
		}
		return k.update("group-key", access.Change{Group: name})
	}})
}
