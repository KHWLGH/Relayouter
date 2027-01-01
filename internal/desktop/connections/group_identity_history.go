package connections

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Manager) groupHistory(before groupSnapshot) (*core.Sheet, error) {
	id := before.source.ID
	versions, err := provider.GroupHistory(id)
	if err != nil {
		return nil, errors.New("无法读取路由组版本历史，请检查本机历史文件")
	}
	for i, v := range versions {
		if v.V <= 0 || i > 0 && v.V <= versions[i-1].V {
			return nil, errors.New("路由组历史版本号异常，请检查本机历史文件")
		}
	}
	sheet := &core.Sheet{Title: "版本历史"}
	sheet.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "路由组 ID", id)
		if len(versions) == 0 {
			widgets.Paragraph(c, "暂无历史版本。保存路由组设置时会记录版本。")
			return
		}
		widgets.Rule(c)
		for i, version := range slices.Backward(versions) {
			widgets.Row(c.Key(version.V), 66).Gap(10).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.Label(c, groupVersionTitle(version), 14, widgets.Ink).FontWeight(600)
					summary := groupVersionSummary(version.Group)
					widgets.Tip(c, widgets.Label(c, summary, 13, widgets.Body), summary)
				})
				if i == len(versions)-1 {
					widgets.Label(c, "最近保存", 13, widgets.Body)
				} else {
					widgets.Button(c, fmt.Sprintf("还原 v%d", version.V), false, func() {
						d.Host.PromptSheet(d.restoreGroup(before, versions, i))
					}).Disabled(d.Saving || d.Providers.Busy)
				}
			})
			widgets.Rule(c)
		}
	}
	return sheet, nil
}

func groupVersionTitle(v provider.GroupVersion) string {
	kind := map[string]string{
		"before": "初始设置", "created": "创建", "changed": "修改", "renamed": "更改 ID",
		"removed": "移除", "found": "恢复自动发现",
	}[v.Kind]
	if v.Kind == "restored" {
		kind = fmt.Sprintf("还原自 v%d", v.From)
	}
	return fmt.Sprintf("v%d  %s  %s", v.V, widgets.Fallback(kind, "已保存"), v.At.Local().Format("2006-01-02 15:04"))
}

// History can contain private notes, rule text, account and gateway key
// bindings. Only show known labels and counts from those snapshots.
func groupVersionSummary(g provider.Group) string {
	route := widgets.RouteLabel(g.Routing)
	if route == g.Routing {
		route = "自定义策略"
	}
	redact := widgets.NameOf(groupRedactions, g.Redact)
	if redact == g.Redact {
		redact = "跟随供应商"
	}
	members := fmt.Sprintf("%d 个成员", len(g.Members))
	if len(g.Match) > 0 {
		members += fmt.Sprintf(" + %d 个模式", len(g.Match))
	}
	return i18n.F("%s，%s，%d 条规则，%s", route, members, len(g.Rules), redact)
}

func (d *Manager) restoreGroup(before groupSnapshot, versions []provider.GroupVersion, index int) *core.Sheet {
	id := before.source.ID
	v := versions[index]
	current := groupByID(before.stored, id)
	if before.source.Auto {
		current = before.source
	}
	sheet := &core.Sheet{Title: "还原路由组", Submit: fmt.Sprintf("还原 v%d", v.V)}
	sheet.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "路由组 ID", id)
		widgets.KeyValue(c, "当前", groupVersionSummary(current))
		widgets.KeyValue(c, fmt.Sprintf("v%d", v.V), groupVersionSummary(v.Group))
		if v.Kind == "found" {
			widgets.Paragraph(c, "将恢复为当前自动发现的组。实际成员取决于当前模型目录。")
			return
		}
		if changes := groupRestoreChanges(current, v.Group); changes != "" {
			widgets.Paragraph(c, "将更新"+changes+"。")
		}
		if before.source.Auto {
			widgets.Paragraph(c, "还原后将转为自定义组，保留当前组 ID。")
		} else {
			widgets.Paragraph(c, "使用此版本的设置覆盖当前路由组，保留当前组 ID。")
		}
	}
	d.bindGroupSave(sheet, before, func() (string, string, error) {
		// A rename carries older versions (and their old IDs) forward.
		// Check the actual history, since version numbers can survive a replacement.
		live, err := provider.GroupHistory(id)
		if err != nil || index >= len(live)-1 || !reflect.DeepEqual(live, versions) {
			return "", "", core.ErrChanged
		}
		if v.Kind == "found" && !provider.FoundChanged()[id] {
			return "", "", errors.New("当前无法自动发现此组，请先检查模型目录")
		}
		if _, err := agent.RestoreGroup(id, v.V); err != nil {
			return before.groupWriteFailure(id)
		}
		return id, fmt.Sprintf("已将路由组还原到 v%d", v.V), nil
	})
	return sheet
}

func groupRestoreChanges(current, target provider.Group) string {
	var changes []string
	if current.Name != target.Name || current.Note != target.Note {
		changes = append(changes, "名称与备注")
	}
	if !slices.Equal(current.Members, target.Members) || !slices.Equal(current.Match, target.Match) ||
		!slices.Equal(current.Off, target.Off) || !slices.Equal(current.Placed, target.Placed) {
		changes = append(changes, "成员与匹配条件")
	}
	if !reflect.DeepEqual(current.Rules, target.Rules) || current.ClassifyPrompt != target.ClassifyPrompt {
		changes = append(changes, "路由规则")
	}
	if current.Context != target.Context || current.Compact != target.Compact || current.Output != target.Output {
		changes = append(changes, "上下文与输出限制")
	}
	if !slices.Equal(current.Keys, target.Keys) || !slices.Equal(current.Accounts, target.Accounts) {
		changes = append(changes, "密钥与账号绑定")
	}
	if current.ListedAs != target.ListedAs {
		changes = append(changes, "Agent 模型引用")
	}
	return strings.Join(changes, "、")
}
