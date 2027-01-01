package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Stored groups include removed IDs. The resolved list also includes found
// groups, pattern matches and the order CopyGroup writes back.
type groupSnapshot struct {
	source           provider.Group
	stored, resolved []provider.Group
}

func groupByID(groups []provider.Group, id string) provider.Group {
	for _, g := range groups {
		if g.ID == id {
			return g
		}
	}
	return provider.Group{}
}

func readGroupSnapshot(id string) (groupSnapshot, error) {
	stored, err := provider.StoredGroups()
	if err != nil {
		return groupSnapshot{}, errors.New("无法读取路由组配置")
	}
	resolved := provider.Groups()
	g := groupByID(resolved, id)
	if g.ID == "" || g.Hidden || g.Auto && groupByID(stored, id).ID != "" {
		return groupSnapshot{}, core.ErrChanged
	}
	return groupSnapshot{source: g, stored: stored, resolved: resolved}, nil
}

func (d *Manager) groupIdentityMenu(c *ui.Context, g, original provider.Group, busy bool) {
	if g.Hidden || g.ID == "" || !g.Auto && original.ID != g.ID {
		return
	}
	widgets.MoreMenu(c.Key(g.ID), "路由组更多操作", func(m *ui.Menu) {
		item := func(title string, form func(groupSnapshot) (*core.Sheet, error)) {
			if !m.Item(i18n.T(title)).Chosen() {
				return
			}
			d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
				before, err := readGroupSnapshot(g.ID)
				if err != nil {
					return nil, err
				}
				if !reflect.DeepEqual(before.source, g) || !reflect.DeepEqual(groupByID(before.stored, g.ID), original) {
					return nil, core.ErrChanged
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return form(before)
			})
		}
		item("复制路由组", d.copyGroup)
		item("修改路由组 ID", d.renameGroup)
		m.Separator()
		item("版本历史", d.groupHistory)
	}).Disabled(busy)
}

// Serialize the recheck and write across group forms. Magpie chooses a new
// free ID on every copy, so even a partially committed form must be spent.
var groupWriteMu sync.Mutex

func (d *Manager) bindGroupSave(sheet *core.Sheet, before groupSnapshot, save func() (id, notice string, err error)) {
	var notice string
	var done bool
	sheet.Apply = func(ctx context.Context) (string, error) {
		groupWriteMu.Lock()
		defer groupWriteMu.Unlock()
		if done {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := settings.LoadChecked(); err != nil {
			return "", errors.New("无法读取模型配置，请修复后重试")
		}
		now, err := readGroupSnapshot(before.source.ID)
		if err != nil {
			return "", err
		}
		if !reflect.DeepEqual(now, before) {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		id, message, err := save()
		if err != nil {
			return "", err
		}
		done, notice = true, message
		return id, nil
	}
	sheet.Success = func(id string) {
		d.GroupMenu = core.Collection{Selected: id}
		d.Tell(notice)
	}
}

func (d *Manager) copyGroup(before groupSnapshot) (*core.Sheet, error) {
	g := before.source
	name := widgets.Fallback(g.Name, g.ID) + " 副本"
	sheet := &core.Sheet{Title: "复制路由组", Submit: "创建副本"}
	sheet.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "来源 ID", g.ID)
		widgets.Paragraph(c, "复制成员、匹配条件和路由规则。副本默认启用，ID 根据名称生成，重名时自动编号。")
		widgets.Input(c, "副本名称", "显示名称", &name).Label(i18n.T("输入副本名称"))
	}
	d.bindGroupSave(sheet, before, func() (string, string, error) {
		title := strings.TrimSpace(name)
		if title == "" {
			return "", "", errors.New("请填写副本名称")
		}
		// With the groups plugin off, CopyGroup's free-ID lookup can miss
		// a saved group and overwrite it instead of numbering the copy.
		if !provider.GroupsServed() && slices.ContainsFunc(before.stored, func(g provider.Group) bool { return !g.Hidden }) {
			return "", "", errors.New("请先启用路由组插件，刷新后再复制")
		}
		saved, err := provider.CopyGroup(g.ID, title)
		if err != nil {
			return before.copyFailure(title)
		}
		return saved.ID, "已复制路由组", nil
	})
	return sheet, nil
}

// CopyGroup returns an empty group when saving the order fails after it
// saved the copy. SaveGroup appends a new group. Require an identifiable
// addition before focusing it, even if a concurrent writer used the name.
func (before groupSnapshot) copyFailure(name string) (string, string, error) {
	after, err := provider.StoredGroups()
	if err == nil && reflect.DeepEqual(after, before.stored) {
		return "", "", errors.New("复制失败，请检查成员、路由规则和配置文件权限")
	}
	if err == nil && len(after) == len(before.stored)+1 {
		added := after[len(after)-1]
		src := before.source
		suffix, numbered := strings.CutPrefix(added.Name, name+" ")
		n, err := strconv.Atoi(suffix)
		sameName := added.Name == name || numbered && err == nil && n >= 2
		sameModels := slices.Equal(added.Match, src.Match) && (len(src.Match) != 0 || slices.Equal(added.Members, src.Members))
		if sameName && sameModels && added.Routing == src.Routing && !added.Hidden && groupByID(before.stored, added.ID).ID == "" {
			return added.ID, "副本已创建，请检查路由组排序", nil
		}
	}
	return before.source.ID, "无法确认复制结果，请先核对路由组列表", nil
}

func (d *Manager) renameGroup(before groupSnapshot) (*core.Sheet, error) {
	g := before.source
	id := g.ID
	sheet := &core.Sheet{Title: "修改路由组 ID", Submit: "更改 ID"}
	sheet.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "当前 ID", g.ID)
		if g.Auto {
			widgets.Paragraph(c, "更改后将转为自定义组，原自动发现组会隐藏。关联的路由组和 Agent 引用将同步更新。")
		} else {
			widgets.Paragraph(c, "同步更新引用此组的路由组、规则和已接入 Agent 的模型选择。")
		}
		widgets.Input(c, "新路由组 ID", "小写字母、数字、点和短横线", &id).Label(i18n.T("输入新路由组 ID"))
	}
	d.bindGroupSave(sheet, before, func() (string, string, error) {
		next := strings.ToLower(strings.TrimSpace(id))
		if next == "" || next != provider.GroupSlug(next) {
			return "", "", errors.New("请使用小写英文字母、数字、点和短横线填写路由组 ID")
		}
		if next == g.ID {
			return "", "", errors.New("请填写新的路由组 ID")
		}
		if groupByID(before.resolved, next).ID != "" || slices.ContainsFunc(before.stored, func(other provider.Group) bool {
			return other.ID == next || other.ID != g.ID && strings.EqualFold(other.ListedAs, next)
		}) {
			return "", "", errors.New("此 ID 已被占用，请换一个")
		}
		moved, err := agent.RenameGroup(g.ID, next)
		if err != nil {
			return before.groupWriteFailure(next)
		}
		if len(moved) > 0 {
			return next, fmt.Sprintf("已更改路由组 ID，同步更新 %d 个 Agent", len(moved)), nil
		}
		return next, "已更改路由组 ID", nil
	})
	return sheet, nil
}

// Renaming or restoring a listed group can fail while updating Agent picks,
// after the group itself was written. Former IDs still resolve in FindGroup.
func (before groupSnapshot) groupWriteFailure(target string) (string, string, error) {
	after, err := provider.StoredGroups()
	from := before.source.ID
	if err == nil {
		old, saved := groupByID(after, from), groupByID(after, target)
		if target != from && (old.ID == "" || old.Hidden) && slices.Contains(saved.Former, from) {
			return target, "ID 已更改，部分关联配置更新失败，请检查 Agent 和路由组", nil
		}
		if reflect.DeepEqual(old, groupByID(before.stored, from)) {
			return "", "", errors.New("保存失败，请检查路由组设置和配置文件权限")
		}
		if target == from {
			return target, "路由组已变更，请检查还原结果和 Agent 引用", nil
		}
	}
	return from, "无法确认保存结果，请先核对路由组和 Agent 引用", nil
}
