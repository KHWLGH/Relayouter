package preferences

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const profileBuildNote = "开发版只能共用 Magpie 目录。要导入副本或使用独立空白目录，请先用 build.ps1 构建 Relayouter。"

// FirstStorage runs before the editor has loaded any preferences. Only
// opening the import preview needs to read the contents of Magpie's files.
func (d *Editor) FirstStorage(c *ui.Context, s datadir.State, done func(string)) {
	source := s.Dir(datadir.Shared)
	widgets.Label(c, "发现已有的 Magpie 数据", 22, widgets.Ink).FontWeight(700).MarginBottom(10)
	backupNote(c, source)
	widgets.Rule(c)
	if datadir.CanUseProfiles() {
		d.firstPrivateOptions(c, s, done)
	} else {
		widgets.Paragraph(c, profileBuildNote)
	}
	storageOption(c, "switch", "直接共用", "两边读写同一份供应商、密钥和账本，修改会影响两边。", func() {
		d.Host.PromptSheet(&core.Sheet{Title: "共用 Magpie 目录", Submit: "确认共用并启动", Transient: true,
			Body: func(c *ui.Context) {
				backupNote(c, source)
				widgets.Paragraph(c, "两款程序将读写同一份数据。在 Relayouter 中修改、删除或恢复配置，也会改变 Magpie 的数据。")
				widgets.Paragraph(c, "首次使用时，Relayouter 会沿用已有的自动备份设置，此后单独保存备份计划。")
			},
			Apply:   func(context.Context) (string, error) { return "", s.Select(datadir.Shared) },
			Success: done,
		})
	})
	if datadir.CanUseProfiles() {
		backupNote(c, "以后可在「设置 → 备份与恢复 → 数据目录与迁移」中切换。").MarginTop(16)
	}
}

func (d *Editor) firstPrivateOptions(c *ui.Context, s datadir.State, done func(string)) {
	storageOption(c, "copy", "导入副本（推荐）", "预览并复制所选数据，之后两边各自保存修改。", func() {
		d.previewStorage(s, s.Dir(datadir.Shared), done)
	})
	storageOption(c, "folder", "独立空白", "从默认配置开始，以后也可以从 Magpie 导入。", func() {
		d.Host.PromptSheet(&core.Sheet{Title: "新建独立空白目录", Submit: "创建并启动", Transient: true,
			Body: func(c *ui.Context) {
				widgets.Paragraph(c, "Relayouter 将在以下位置新建独立目录，使用默认设置和空白账本。")
				backupNote(c, s.ProfilesDir())
			},
			Apply:   func(ctx context.Context) (string, error) { return "", s.Create(ctx) },
			Success: done,
		})
	})
}

func storageOption(c *ui.Context, icon, title, detail string, open func()) {
	widgets.Action(c, title, open).FillWidth().Padding(12).Gap(14).MarginY(4).Shrink(0).Children(func() {
		widgets.Icon(c, icon, 20, widgets.Ink)
		widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
			widgets.Heading(c, title)
			ui.Text(c, i18n.T(detail)).FillWidth().Font(c.Theme().Font).FontSize(14).LineHeight(1.5).TextColor(widgets.Body)
		})
		widgets.Icon(c, "next", 16, widgets.Body)
	})
	widgets.Rule(c)
}
