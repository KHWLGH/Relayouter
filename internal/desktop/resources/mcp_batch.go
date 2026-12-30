package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) serverBatch(lib *ResourceLibrary, action string) {
	check := action == "检查连接"
	look := false
	rows := lib.Categories["MCP 服务"]
	selected := make([]bool, len(rows))
	query, mode := "", "禁用"
	var health map[string]library.ServerHealth
	var names []string
	form := &core.Sheet{Back: true, Title: action, Submit: "应用", Transient: check, Resume: check}
	if check {
		form.Submit = "开始检查"
	}
	form.Body = func(c *ui.Context) {
		if check {
			widgets.Paragraph(c, "按已保存配置启动或连接所选服务。检查完成后可选中服务查看工具。")
			widgets.Checked(c, "同时检查系统钥匙串中的 Agent 登录状态", &look)
		} else {
			widgets.Choice(c, "操作", &mode, []string{"禁用", "启用"})
			widgets.Paragraph(c, "禁用会暂停全局与项目分配。启用将恢复此前保存的分配。")
		}
		resourcePicker(c, "服务", rows, selected, &query, true)
	}
	form.Apply = func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		names = nil
		on := mode == "启用"
		for i, r := range rows {
			if selected[i] && (check || r.disabled == on) {
				names = append(names, r.Name)
			}
		}
		if len(names) == 0 {
			if check {
				return "", errors.New("请至少选择一个服务")
			}
			return "", fmt.Errorf("请选择要%s的服务", mode)
		}
		if !check {
			return changeResult(fmt.Sprintf("已%s %d 个服务", mode, len(names)), libraryResult(library.ServersOn(names, on)))
		}
		run, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var err error
		if look {
			health, err = library.CheckServersLooking(run, names)
		} else {
			health, err = library.CheckServers(run, names, true)
		}
		if err != nil {
			return "", errors.New("检查失败，请核对资源库配置")
		}
		return "", bundleCurrent(ctx, lib)
	}
	form.Success = func(msg string) {
		if !check {
			d.Tell(msg)
			return
		}
		d.Host.PromptSheet(&core.Sheet{Back: true, Title: "连接检查结果", Body: func(c *ui.Context) {
			for _, name := range names {
				h := health[name]
				if h.State == "" {
					widgets.KeyValue(c, name, "未完成")
					continue
				}
				note, err := serverFeedback(h)
				if err == nil {
					widgets.LinkRow(c, name, note, func() { d.serverTools(lib, name, &h) })
					continue
				}
				widgets.KeyValue(c, name, err.Error())
			}
		}})
	}
	d.Host.PromptSheet(form)
}

func (d *Library) scanResources(lib *ResourceLibrary, kind string) {
	d.Host.Prepare("本机扫描", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		if !skillscan.On() {
			return nil, errors.New("本机扫描已关闭")
		}
		scan := library.ScanServers
		if kind == "技能" {
			scan = library.ScanSkills
		}
		results, err := scan()
		if err != nil {
			return nil, err
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		names := slices.Sorted(maps.Keys(results))
		return &core.Sheet{Back: true, Title: kind + "扫描结果", Body: func(c *ui.Context) {
			if len(results) == 0 {
				widgets.Empty(c, "已扫描的资源中未发现警告或提示")
			}
			for _, name := range names {
				item := results[name]
				widgets.LinkRow(c, name, fmt.Sprintf("%d 条警告 · %d 条提示", item.Warns, item.Notes), func() { d.scanResource(lib, kind, name) })
			}
		}}, nil
	})
}

func (d *Library) scanResource(lib *ResourceLibrary, kind, name string) {
	d.Host.Prepare("本机扫描", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		scan := library.ScanServer
		if kind == "技能" {
			scan = library.ScanSkill
		}
		report, err := scan(name)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Back: true, Title: name, Body: func(c *ui.Context) { bundleFindings(c, report) }}, ctx.Err()
	})
}
