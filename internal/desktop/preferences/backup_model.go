package preferences

import (
	"errors"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
)

func restoreError(err error) error {
	switch {
	case errors.Is(err, modelbackup.ErrProviderChanged):
		return errors.New("供应商在恢复后又有变动。为保留后续修改，已停止回退。")
	case errors.Is(err, modelbackup.ErrTarget):
		return errors.New("同名供应商的地址不同。为避免沿用其他服务的密钥或请求头，请先核对供应商 ID。")
	case errors.Is(err, modelbackup.ErrChanged):
		return errors.New("模型配置已变化，请重新预览")
	default:
		return errors.New("无法校验快照或保存恢复前副本，请检查配置和目录权限")
	}
}

func previewModels(c *ui.Context, v modelbackup.Review, parts backup.Parts, details *bool) {
	if v.ExactHistory {
		widgets.Paragraph(c, "暂存自选、离线列表、收藏和最近使用将还原到快照时的状态，包括空列表。")
	}
	if parts.Settings && !v.Undo {
		widgets.Paragraph(c, "同一客户端的模型显示方式以备份中的明确选择为准，未指定的保留本机设置。")
	}
	if v.Protected {
		widgets.Paragraph(c, "副本含本机加密保护的私密设置，将一并恢复。")
	}
	count := 0
	if parts.Providers && v.ScopedProviders && v.ProviderCount > 0 {
		widgets.Paragraph(c, "受影响的供应商将恢复原有密钥，原来没有密钥的将清空密钥。")
	}
	if parts.Providers && len(v.RemovedProviders) > 0 {
		widgets.RawParagraph(c, i18n.F("将移除上次恢复时新增的 %d 个供应商。", len(v.RemovedProviders)))
		count += len(v.RemovedProviders)
	}
	if parts.Providers && len(v.ExistingProviders) > 0 {
		widgets.RawParagraph(c, i18n.F("将替换 %d 个同名供应商及其自选模型。", len(v.ExistingProviders)))
		count += len(v.ExistingProviders)
	}
	affected := len(v.New) + len(v.Replaced) + len(v.Kept)
	if parts.Settings && affected > 0 {
		if v.Undo {
			widgets.RawParagraph(c, i18n.F("单模型设置将新增 %d 项、更新 %d 项、移除 %d 项。", len(v.New), len(v.Replaced), len(v.Kept)))
		} else {
			widgets.RawParagraph(c, i18n.F("单模型设置将新增 %d 项、更新 %d 项、保留本机独有的 %d 项。", len(v.New), len(v.Replaced), len(v.Kept)))
		}
		count += affected
	}
	if count == 0 {
		return
	}
	widgets.Checked(c, "查看受影响的供应商和模型 ID", details)
	if !*details {
		return
	}
	show := func(label string, ids []string) {
		for _, id := range ids {
			widgets.RawKeyValue(c, i18n.T(label), backupName(id))
		}
	}
	if parts.Providers {
		show("移除供应商", v.RemovedProviders)
		show("替换供应商", v.ExistingProviders)
	}
	if parts.Settings {
		show("新增模型设置", v.New)
		show("更新模型设置", v.Replaced)
		if v.Undo {
			show("移除模型设置", v.Kept)
		} else {
			show("保留模型设置", v.Kept)
		}
	}
}
