package connections

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type aliasRow struct {
	key, name, target string
}

type keyAliases struct {
	key     Caller
	choices []widgets.NamedValue
	items   map[string]widgets.Item
	rows    []*aliasRow
	visible []*aliasRow
	list    ui.ListState
	query   string
	next    int
	focus   *aliasRow
}

func (d *Manager) editKeyAliases(k Caller) {
	title := "模型别名   /   " + k.Name
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		edit, err := readKeyAliases(ctx, k)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: title, Body: edit.view, Apply: edit.save}, nil
	})
}

func readKeyAliases(ctx context.Context, k Caller) (*keyAliases, error) {
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	defer provider.Hold()()
	choices, items, err := modelTargets(ctx, access.MayName(k.ID))
	if err != nil {
		return nil, err
	}
	e := &keyAliases{key: k, choices: choices, items: items}
	// Keep previously saved names for offline models visible. A change
	// of permissions can also leave an alias that needs to be removed.
	for _, name := range slices.Sorted(maps.Keys(k.Aliases)) {
		e.appendRow(name, k.Aliases[name])
	}
	e.list.Key = func(i int) any { return e.visible[i].key }
	e.filter()
	return e, nil
}

// The row key must survive a rename, a search and deletion of a neighbor.
func (e *keyAliases) appendRow(name, target string) *aliasRow {
	e.next++
	row := &aliasRow{key: strconv.Itoa(e.next), name: name, target: target}
	e.rows = append(e.rows, row)
	return row
}

func (e *keyAliases) add(target string) {
	e.focus = e.appendRow("", target)
	e.query = ""
	e.filter()
	e.list.ScrollTo(len(e.visible)-1, ui.End)
}

func (e *keyAliases) filter() {
	e.visible = e.visible[:0]
	for _, row := range e.rows {
		item := e.items[row.target]
		if widgets.Matches(e.query, row.name, row.target, item.Name, item.Note) {
			e.visible = append(e.visible, row)
		}
	}
	e.list.ScrollTo(0, ui.Start)
}

func (e *keyAliases) save(ctx context.Context) (string, error) {
	aliases := make(map[string]string, len(e.rows))
	seen := make(map[string]bool, len(e.rows))
	for _, row := range e.rows {
		name := strings.TrimSpace(row.name)
		if name == "" {
			return "", fmt.Errorf("请为 %s 填写别名，或移除这一行", row.target)
		}
		lower := strings.ToLower(name)
		if seen[lower] {
			return "", fmt.Errorf("别名 %s 重复，名称不区分大小写", name)
		}
		seen[lower] = true
		aliases[name] = row.target
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Magpie checks name syntax and the key's effective access again,
	// including account groups which may have changed since opening.
	return e.key.update("aliases-key", access.Change{Aliases: aliases})
}

func (e *keyAliases) view(c *ui.Context) {
	widgets.Label(c, "应用可用别名请求模型，网关按目标模型检查权限。", 14, widgets.Body)
	if e.key.Group != "" {
		widgets.Label(c, "将同步到密钥组   /   "+e.key.Group, 13, widgets.Body).MarginTop(8)
	}
	widgets.Row(c, 55).Gap(8).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索模型别名", &e.query, "搜索别名、模型或路由组")).Label("搜索模型别名").OnChange(e.filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if e.query != "" {
			widgets.Quick(c, "close", "清除别名搜索", func() { e.query = ""; e.filter() })
		}
		widgets.PickValue(c, "添加别名", "plus", "添加别名", "", e.choices, e.add).
			Width(100).Disabled(len(e.choices) == 0 || len(e.rows) >= access.MaxAliases)
	})
	if len(e.visible) == 0 {
		switch {
		case e.query != "":
			widgets.Empty(c, "没有匹配的别名")
		case len(e.choices) == 0:
			widgets.Empty(c, "没有可用模型，请检查模型和账号范围")
		default:
			widgets.Empty(c, "点击「添加别名」选择模型或路由组")
		}
		return
	}
	widgets.Row(c, 32).Gap(8).Children(func() {
		widgets.Label(c, "应用使用的名称", 13, widgets.Body).Width(187)
		widgets.Flex(widgets.Label(c, "目标模型", 13, widgets.Body))
		widgets.Label(c, fmt.Sprintf("%d / %d", len(e.rows), access.MaxAliases), 12, widgets.Body)
	})
	widgets.Rule(c)
	_, h := c.Size()
	ui.List(c.Key("密钥别名"), &e.list, len(e.visible), func(i int) {
		row := e.visible[i]
		widgets.Row(c.Key(row.key), 48).Gap(8).Children(func() {
			field := ui.TextInput(c.Key("名称"), &row.name).Label("模型别名 "+row.key).Placeholder("输入别名").
				Width(164).Height(30).PaddingX(8).Background(widgets.Soft).Border(1, widgets.Line).Radius(6).FontSize(13)
			if row == e.focus {
				field.Focus()
				e.focus = nil
			}
			widgets.Icon(c, "next", 15, widgets.Body)
			name := row.target
			if _, ok := e.items[row.target]; !ok {
				name = "未列出   /   " + name
			}
			widgets.Flex(widgets.PickValue(c, "别名目标 "+row.key, "model", name, row.target, e.choices, func(target string) {
				row.target = target
			})).Disabled(len(e.choices) == 0)
			widgets.Tip(c, widgets.IconAction(c, "close", "移除别名 "+row.key, func() {
				e.rows = slices.DeleteFunc(e.rows, func(v *aliasRow) bool { return v == row })
				e.filter()
			}), "移除别名")
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(e.visible))*49, max(98, h-289)))
}
