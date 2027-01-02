package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (p ProviderInfo) identitySource(before *provider.Provider) (*provider.Provider, error) {
	if provider.FileError() != nil {
		return nil, errors.New("无法读取供应商配置")
	}
	live, err := p.requestTarget()
	if err != nil || live.Account != nil || live.Shown() != p.Name || live.Icon != p.Icon {
		return nil, core.ErrChanged
	}
	if before != nil && !reflect.DeepEqual(before, live) {
		return nil, core.ErrChanged
	}
	return live, nil
}

func newProviderID(input, current string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(input))
	if id == "" || id != provider.Slug(id) {
		return "", errors.New("请使用小写英文字母、数字和短横线填写供应商 ID")
	}
	if id == current {
		return "", errors.New("请填写新的供应商 ID")
	}
	switch id {
	case "magpie", "group", "auto":
		return "", errors.New("此 ID 由网关保留，请换一个")
	}
	return id, nil
}

func (d *Manager) copyProvider(p ProviderInfo) {
	d.Host.Prepare("复制供应商", func(ctx context.Context) (*core.Sheet, error) {
		before, err := p.identitySource(nil)
		if err != nil {
			return nil, err
		}
		id := provider.FreeID(provider.Slug(p.ID + "-copy"))
		name := p.Name + " 副本"
		notice := "已复制供应商"
		sheet := &core.Sheet{Title: "复制供应商", Submit: "创建副本"}
		sheet.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "来源", p.Name)
			widgets.KeyValue(c, "服务地址", p.DisplayHost())
			widgets.Paragraph(c, "副本使用相同的接口地址、认证凭据和模型配置。创建后可独立编辑。")
			widgets.Input(c, "副本名称", "显示名称", &name).Label(i18n.T("输入副本名称"))
			widgets.Input(c, "副本 ID", "小写字母、数字和短横线", &id).Label(i18n.T("输入副本 ID"))
		}
		sheet.Apply = func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if strings.TrimSpace(name) == "" {
				return "", errors.New("请填写副本名称")
			}
			next, err := newProviderID(id, p.ID)
			if err != nil {
				return "", err
			}
			source, err := p.identitySource(before)
			if err != nil {
				return "", err
			}
			if provider.FreeID(next) != next {
				return "", errors.New("此 ID 已被使用，请换一个")
			}
			// Keep credentials in the original provider representation.
			// Aliases and accounting history belong to the original ID alone.
			source.ID, source.Name = next, strings.TrimSpace(name)
			source.Was, source.Gave, source.Edited = nil, nil, time.Time{}
			source.DisplayName, source.ShownAs = "", ""
			source.Unlisted, source.HideGrouped = false, false
			saved, err := copyWithModelIdentity(*source, p.ID)
			if err != nil {
				return "", providerSaveError(err)
			}
			// A retry after AddCopy would create a second copy. Report
			// partial success and focus the provider that was actually saved.
			if _, err := settings.LoadChecked(); err != nil {
				notice = "已创建副本，无法读取 Agent 的模型选择"
			} else if live, err := provider.Find(saved); err != nil || live.ID != saved {
				notice = "已创建副本，请刷新后检查模型"
			} else if _, err := provider.JoinPicks(*live, nil); err != nil {
				notice = "已创建副本，未能同步 Agent 的模型选择"
			}
			return saved, nil
		}
		sheet.Success = func(id string) {
			d.selectAccount(id, "")
			d.Tell(notice)
		}
		return sheet, ctx.Err()
	})
}

func (d *Manager) renameProvider(p ProviderInfo) {
	if panel := d.modelPanels[p.ID]; panel != nil && panel.pending() {
		d.ReportError(errors.New("请先保存或取消模型修改"))
		return
	}
	d.Host.Prepare("修改供应商 ID", func(ctx context.Context) (*core.Sheet, error) {
		before, err := p.identitySource(nil)
		if err != nil {
			return nil, err
		}
		id := p.ID
		notice := "已修改供应商 ID"
		sheet := &core.Sheet{Title: "修改供应商 ID", Submit: "更改 ID"}
		sheet.Body = func(c *ui.Context) {
			widgets.KeyValue(c, p.Name, p.ID)
			widgets.Paragraph(c, "同步更新自选、收藏、离线列表、路由组和已接入 Agent 的引用。历史用量归到新 ID。目标已有配置时会停止。")
			widgets.Input(c, "新供应商 ID", "小写字母、数字和短横线", &id).Label(i18n.T("输入新供应商 ID"))
		}
		sheet.Apply = func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			next, err := newProviderID(id, p.ID)
			if err != nil {
				return "", err
			}
			if _, err := p.identitySource(before); err != nil {
				return "", err
			}
			if other, _ := provider.Find(next); other != nil && other.ID == next {
				return "", errors.New("此供应商 ID 已被使用，请换一个")
			}
			if _, err := settings.LoadChecked(); err != nil {
				return "", errors.New("无法读取模型配置，请修复后重试")
			}
			moved, err := p.moveProvider(ctx, before, next)
			if err != nil {
				// The provider can already have moved even if writing one
				// of the agent configs failed. Do not offer a stale rename.
				live, _ := provider.Find(next)
				old, _ := provider.Find(p.ID)
				if live == nil || live.ID != next || old != nil && old.ID == p.ID {
					return "", providerSaveError(err)
				}
				notice = "已更改 ID，部分关联配置未能更新，请检查 Agent 和路由组"
			} else if len(moved) > 0 {
				notice = fmt.Sprintf("已更改 ID，同步更新 %d 个 Agent", len(moved))
			}
			return next, nil
		}
		sheet.Success = func(id string) {
			d.selectAccount(id, "")
			d.Host.RepriceUsage()
			d.Tell(notice)
		}
		return sheet, ctx.Err()
	})
}
