package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Mirror Magpie's serversSynced. An unreadable sync configuration is
// insufficient evidence that this machine can account for every call.
func syncsMCP() bool {
	if _, err := os.Stat(filepath.Join(settings.Dir(), "sync.json")); errors.Is(err, os.ErrNotExist) {
		return false
	}
	c, ok := davsync.Load()
	return !ok || (c.Library == nil || *c.Library) && (c.MCP == nil || *c.MCP)
}

func (lib *ResourceLibrary) idleRows(ctx context.Context) ([]Resource, string, error) {
	if err := bundleCurrent(ctx, lib); err != nil {
		return nil, "", err
	}
	if !lib.hub {
		return nil, "MCP Hub 已关闭，无法根据本机调用记录判断服务是否闲置。", nil
	}
	if syncsMCP() {
		return nil, "服务可能在其他设备上使用，无法根据本机调用记录判断。", nil
	}
	last, ok := usage.ServerLastUsed()
	if !ok {
		return nil, "无法读取完整的本机调用记录，暂不列出闲置服务。", nil
	}
	if err := bundleCurrent(ctx, lib); err != nil {
		return nil, "", err
	}
	idle := library.UnusedServers(last, ok, false, time.Now())
	byName := make(map[string]library.UnusedServer, len(idle))
	for _, s := range idle {
		byName[s.Name] = s
	}
	var rows []Resource
	for _, row := range lib.Categories["MCP 服务"] {
		if s, found := byName[row.Name]; found {
			row.Note = fmt.Sprintf("已观察 %d 天，未发现调用", s.Days)
			if !s.LastUsed.IsZero() {
				row.Note = i18n.F("最近调用于 %s，已闲置 %d 天", s.LastUsed.Local().Format("2006-01-02"), s.Days)
			}
			rows = append(rows, row)
		}
	}
	return rows, "", bundleCurrent(ctx, lib)
}

func (d *Library) idleServers(lib *ResourceLibrary) {
	d.Host.Prepare("检查闲置服务", func(ctx context.Context) (*core.Sheet, error) {
		rows, note, err := lib.idleRows(ctx)
		if err != nil {
			return nil, err
		}
		selected := make([]bool, len(rows))
		var query string
		sheet := &core.Sheet{Back: true, Title: "检查闲置服务", Body: func(c *ui.Context) {
			if note != "" {
				widgets.Paragraph(c, note)
				return
			}
			widgets.Paragraph(c, "仅列出本机 Hub 能记录全部调用、至少 30 天未使用的服务。没有调用记录时，从首次检查开始计时。直连、项目和跨设备服务不参与判断。")
			if len(rows) == 0 {
				widgets.Empty(c, "暂无符合条件的服务")
				return
			}
			resourcePicker(c, "服务", rows, selected, &query, true)
		}}
		if len(rows) > 0 {
			sheet.Submit = "预览禁用"
			sheet.SubmitLocal = func() {
				var chosen []Resource
				for i, row := range rows {
					if selected[i] {
						chosen = append(chosen, row)
					}
				}
				if len(chosen) == 0 {
					sheet.Issue = "请至少选择一个服务"
					return
				}
				sheet.Issue = ""
				d.confirmIdleServers(lib, chosen)
			}
		}
		return sheet, nil
	})
}

func (d *Library) confirmIdleServers(lib *ResourceLibrary, chosen []Resource) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "禁用闲置服务", Submit: "确认禁用", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "禁用后，以下服务将从已分配的 Agent 中撤下。配置和原有分配会保留，可在服务详情中重新启用。")
		for _, r := range chosen {
			widgets.KeyValue(c, r.Name, impact(r))
		}
	}, Apply: func(ctx context.Context) (string, error) {
		// A call made during the preview must cancel the operation, even
		// when no configuration file changed.
		rows, _, err := lib.idleRows(ctx)
		if err != nil {
			return "", err
		}
		for _, item := range chosen {
			if !slices.ContainsFunc(rows, func(r Resource) bool { return r.Name == item.Name }) {
				return "", errors.New("服务的使用情况已变化，请重新检查")
			}
		}
		plan, err := lib.planBatch(ctx, "MCP 服务", "", chosen, batchDisable, nil)
		if err != nil {
			return "", err
		}
		return lib.applyBatch(ctx, plan)
	}, Success: d.Tell})
}
