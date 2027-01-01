package preferences

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Editor) OpenStorage() {
	d.Host.Prepare("数据目录与迁移", func(context.Context) (*core.Sheet, error) {
		s, err := datadir.Read()
		if err != nil {
			return nil, err
		}
		return d.storageSheet(s), nil
	})
}

func (d *Editor) storageSheet(s datadir.State) *core.Sheet {
	return &core.Sheet{Title: "数据目录与迁移", Body: func(c *ui.Context) {
		widgets.SheetLink(c, "当前目录", s.Name(s.Active), func() { d.openFolder(s.Dir(s.Active)) })
		backupNote(c, s.Dir(s.Active)).MarginTop(8)
		if !datadir.CanUseProfiles() {
			widgets.Paragraph(c, profileBuildNote)
			return
		}
		if s.Pending != "" {
			widgets.SectionLabel(c, "重启后使用"+s.Name(s.Pending))
			widgets.Paragraph(c, s.Dir(s.Pending))
			widgets.Paragraph(c, "重启前的修改仍写入当前目录。取消切换会保留已创建的目录。")
			widgets.SheetLink(c, "立即重启", "切换目录", func() {
				d.Host.PromptSheet(nil)
				d.Host.RestartUpdated()
			})
			widgets.SheetLink(c, "取消切换", "继续使用当前目录", func() {
				d.Host.PromptSheet(&core.Sheet{Title: "取消切换", Submit: "确认取消", Back: true, Transient: true,
					Body: func(c *ui.Context) {
						widgets.Paragraph(c, "继续使用"+s.Name(s.Active)+"，以后可再次选择其他目录。")
					},
					Apply:   func(context.Context) (string, error) { return "", s.Select(s.Active) },
					Success: func(string) { d.Tell("已取消切换") },
				})
			})
			return
		}
		widgets.SectionLabel(c, "建立独立目录")
		reopen := func(string) { d.OpenStorage() }
		widgets.SheetLink(c, "从 Magpie 导入", "预览本机数据", func() { d.previewStorage(s, s.Dir(datadir.Shared), reopen) })
		widgets.SheetLink(c, "选择其他目录", "从旧安装或便携版导入", func() { d.previewStorage(s, "", reopen) })
		widgets.SheetLink(c, "新建空白目录", "使用默认配置", func() { d.switchStorage(s, "") })
		if len(s.Profiles) > 0 && (!datadir.Portable() || len(s.Profiles) > 1) {
			widgets.SectionLabel(c, "切换数据目录")
			if !datadir.Portable() && s.Active != datadir.Shared {
				widgets.SheetLink(c, "共用 Magpie 目录", "直接读写", func() { d.switchStorage(s, datadir.Shared) })
			}
			for _, profile := range s.Profiles {
				if profile.ID == s.Active {
					continue
				}
				widgets.SheetLink(c.Key(profile.ID), profile.Name, "切换", func() { d.switchStorage(s, profile.ID) }).Label(profile.ID)
			}
		}
		note := "独立目录分别保存供应商、资源库、插件和账本。窗口偏好和 Agent 自己的配置文件仍在本机共用。"
		if datadir.Portable() {
			note = "便携版的档案和窗口偏好保存在程序旁的 data 文件夹中。导入安装版时，请选择安装版在此页显示的当前目录。Agent 仍使用本机配置。"
		}
		backupNote(c, note).MarginTop(10)
	}}
}

func (d *Editor) switchStorage(s datadir.State, id string) {
	title, submit, path := "切换至"+s.Name(id), "下次启动时切换", s.Dir(id)
	note := "切换后可在这里选回原目录。两个目录的数据各自保存。"
	if id == "" {
		title, submit, path = "新建空白目录", "创建并安排切换", s.ProfilesDir()
		note = "将在此处建立独立子目录。重启后使用默认配置，原目录可以随时切回。"
	} else if id == datadir.Shared {
		note = "重启后直接读写 Magpie 的供应商、密钥和账本。独立目录中的修改仅保存在原处。"
	}
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: submit, Back: true, Transient: true,
		Body: func(c *ui.Context) {
			widgets.Paragraph(c, path)
			widgets.Paragraph(c, note)
		},
		Apply: func(ctx context.Context) (string, error) {
			if id == "" {
				return "", s.Create(ctx)
			}
			return "", s.Select(id)
		},
		Success: func(string) { d.OpenStorage() },
	})
}

func (d *Editor) previewStorage(s datadir.State, dir string, done func(string)) {
	d.Host.Prepare("预览本机数据", func(ctx context.Context) (*core.Sheet, error) {
		source := dir
		if source == "" {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Directory: true, Title: "选择存放配置文件的目录"})
			if err != nil {
				return nil, err
			}
			if len(paths) == 0 {
				return d.storageSheet(s), nil
			}
			source = paths[0]
		}
		p, err := datadir.Scan(ctx, source)
		if err != nil {
			return nil, err
		}
		return importSelection(s, p, done), nil
	})
}

func importTotal(p *datadir.Preview) string {
	n, size := p.Total()
	return i18n.F("共 %d 个文件，%s", n, backupSize(size))
}

func importHTTPSNotice(c *ui.Context, p *datadir.Preview) {
	for _, g := range p.Groups {
		if g.IncludesMTLS && g.Selected && g.Issue == "" {
			widgets.Paragraph(c, i18n.F("「%s」会复制 mtls 目录，其中可能包含证书颁发机构的私钥。导入后，撤销客户端证书需在两边分别操作。", i18n.T(g.Title)))
		}
	}
	if p.HTTPSExcluded {
		widgets.Paragraph(c, "来源目录中的 https 文件夹不会复制。若局域网使用自备 HTTPS 证书，导入后请核对网关证书和其他设备的信任设置。")
	}
}

func importSelection(s datadir.State, p *datadir.Preview, done func(string)) *core.Sheet {
	return &core.Sheet{Title: "选择导入内容", Submit: "下一步", Back: true, Transient: true,
		Body: func(c *ui.Context) {
			widgets.Paragraph(c, p.Source)
			widgets.Paragraph(c, "仅导入可信来源。配置、资源和插件可能包含密钥或本机路径，第三方插件导入后默认停用。")
			for i := range p.Groups {
				g := &p.Groups[i]
				if g.Issue != "" {
					widgets.Checked(c, g.Title, &g.Selected).Disabled(true)
					widgets.Paragraph(c, g.Issue)
				} else {
					widgets.Row(c, 46).Gap(8).Children(func() {
						widgets.Flex(ui.Checkbox(c.Key(g.Title), &g.Selected, i18n.T(g.Title)))
						widgets.Label(c, i18n.F("%d 个文件，%s", g.Count(), backupSize(g.Bytes)), 13, widgets.Body)
					})
				}
				widgets.Rule(c)
			}
			widgets.KeyValue(c, "已选", importTotal(p))
			importHTTPSNotice(c, p)
			if p.Skipped > 0 {
				widgets.Paragraph(c, fmt.Sprintf("共跳过 %d 项，包括运行文件、缓存或不在导入范围内的内容。", p.Skipped))
			}
		},
		Apply: func(context.Context) (string, error) {
			return "", p.ValidateSelection()
		},
		Next: func() *core.Sheet { return importConfirmation(s, p, done) },
	}
}

func importConfirmation(s datadir.State, p *datadir.Preview, done func(string)) *core.Sheet {
	var cancelCopy atomic.Pointer[context.CancelFunc]
	submit := "复制到独立目录"
	note := "重启后切换，可随时切回当前目录。"
	if s.Active == "" {
		submit = "导入副本并启动"
		note = "复制完成后，Relayouter 将使用这份独立副本。"
		if p.GatewayPaused {
			note += "来源网关已暂停。首次设置时沿用暂停状态，已有的启动偏好优先。"
		}
	}
	return &core.Sheet{Title: "确认导入", Submit: submit, Back: true, Transient: true,
		Body: func(c *ui.Context) {
			var labels []string
			for _, g := range p.Groups {
				if g.Selected {
					labels = append(labels, g.Title)
				}
			}
			widgets.Heading(c, "来源")
			widgets.Paragraph(c, p.Source)
			widgets.Heading(c, "目标")
			widgets.Paragraph(c, s.ProfilesDir()+" 下的新目录")
			widgets.Heading(c, importTotal(p))
			widgets.Paragraph(c, strings.Join(labels, "\n"))
			importHTTPSNotice(c, p)
			widgets.Paragraph(c, note+"第三方插件需手动启用，自动备份使用新目录。")
		},
		Progress: func(c *ui.Context) {
			widgets.Empty(c, "正在复制并核对文件…")
			if cancel := cancelCopy.Load(); cancel != nil {
				widgets.Button(c, "取消复制", false, *cancel)
			} else {
				c.After(100 * time.Millisecond)
			}
		},
		Apply: func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			cancelCopy.Store(&cancel)
			defer cancelCopy.Store(nil)
			err := s.Import(ctx, p)
			if errors.Is(err, context.Canceled) {
				return "", errors.New("复制已取消，可以重新尝试")
			}
			return "", err
		},
		Success: done,
	}
}
