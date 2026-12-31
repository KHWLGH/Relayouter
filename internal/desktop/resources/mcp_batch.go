package resources

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) serverBatch(lib *ResourceLibrary, action string) {
	rows := lib.Categories["MCP 服务"]
	selected := make([]bool, len(rows))
	var query string
	var health map[string]library.ServerHealth
	var names []string
	form := &core.Sheet{Back: true, Title: action, Submit: "开始检查", Transient: true, Resume: true}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "按已保存配置启动或连接所选服务。检查完成后可选中服务查看工具。")
		resourcePicker(c, "服务", rows, selected, &query, true)
	}
	form.Apply = func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		names = nil
		for i, r := range rows {
			if selected[i] {
				names = append(names, r.Name)
			}
		}
		if len(names) == 0 {
			return "", errors.New("请至少选择一个服务")
		}
		run, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var err error
		health, err = library.CheckServers(run, names, true)
		if err != nil {
			return "", errors.New("检查失败，请核对资源库配置")
		}
		return "", bundleCurrent(ctx, lib)
	}
	form.Success = func(string) {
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
