package preferences

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (p *backupPage) configureSync(s syncStatus, temporary bool) {
	title := "配置同步"
	if temporary {
		title = "临时预览"
	} else if s.server != "" {
		title = "同步设置"
	}
	p.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		cfg, err := s.editConfig()
		if err != nil {
			return nil, err
		}
		drafts := make(map[string]syncForm, len(syncServices))
		for _, service := range syncServices {
			drafts[service.Value] = newSyncForm(cfg, service.Value)
		}
		initial, ok := drafts[cfg.Kind()]
		if !ok {
			initial = drafts["WebDAV"]
		}
		f := initial
		accountsOff := settings.AccountDiscoveryOff()
		var advanced bool
		sheet := &core.Sheet{Title: title, Transient: true, Dirty: func() bool {
			return f != initial
		}, Body: func(c *ui.Context) {
			widgets.ChoiceBar(c, "同步服务", f.kind, syncServices, false, func(kind string) {
				f, advanced = drafts[kind], false
			}).MarginBottom(10)
			selected := drafts[f.kind]
			ui.Column(c.Key(f.kind)).FillWidth().Shrink(0).Children(func() {
				switch {
				case temporary:
					widgets.Paragraph(c, "只读比较配置差异，凭据仅供本次预览。")
				case s.server == "":
					widgets.Paragraph(c, "默认手动双向同步，预览并确认后执行。")
				case s.kind == f.kind:
					widgets.KeyValue(c, s.mode, "保留原定时设置 "+s.interval)
					widgets.Paragraph(c, "目标和账号未变时，留空可沿用已有凭据和同步口令。")
				default:
					widgets.Paragraph(c, "保存后切换服务，原连接信息保留在本机。切换时需填写同步口令。")
					if selected.address != "" || selected.keepAddress {
						widgets.Paragraph(c, "已载入之前的连接，目标未变时可留空沿用服务凭据。")
					}
				}
				f.connection(c, selected, &advanced)
				widgets.Input(c, "同步口令", "用于加密备份，与服务凭据分开设置", &f.passphrase).Password()
				if !temporary {
					widgets.Input(c, "确认同步口令", "再次输入同步口令", &f.repeat).Password()
				}
				f.scope(c, temporary, accountsOff && !selected.signIns)
				if !temporary {
					widgets.Rule(c)
					ui.Box(c).Height(10)
					widgets.Paragraph(c, "服务凭据和同步口令将保存在本机。")
					widgets.Checked(c, "确认保存在本机", &f.confirmed)
				}
			})
		}, Dismiss: func() {
			f = syncForm{}
		}}
		if temporary {
			var plan davsync.Plan
			sheet.Submit = "读取预览"
			sheet.Apply = func(ctx context.Context) (string, error) {
				result, err := temporaryPlan(ctx, f)
				plan = result
				return "", err
			}
			sheet.Success = func(string) {
				p.Host.PromptSheet(p.syncPlanSheet(syncStatus{}, plan))
			}
		} else {
			sheet.Submit = "仅保存配置"
			sheet.Apply = func(ctx context.Context) (string, error) {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				return "", f.save(s)
			}
			sheet.Success = func(string) {
				p.refresh()
				p.Tell("同步配置已保存，可打开同步预览")
			}
		}
		return sheet, ctx.Err()
	})
}

func (f *syncForm) connection(c *ui.Context, initial syncForm, advanced *bool) {
	if initial.keepAddress {
		label := "撤销更换地址"
		if f.keepAddress {
			widgets.Paragraph(c, "已隐藏含特殊参数的地址。保存时会原样保留。")
			label = "更换 " + f.kind + " 地址"
		}
		widgets.Button(c, label, false, func() {
			f.keepAddress = !f.keepAddress
			f.address, f.endpoint, f.user = "", "", initial.user
			f.password, f.passphrase, f.repeat, f.confirmed = "", "", "", false
		})
	}
	switch f.kind {
	case "WebDAV":
		if !f.keepAddress {
			widgets.Input(c, "WebDAV 地址", "https://…", &f.address)
		}
		widgets.Input(c, "用户名", "匿名访问可留空", &f.user)
		widgets.Input(c, "服务密码", "匿名访问可留空", &f.password).Password()
	case "S3":
		if !f.keepAddress {
			widgets.Input(c, "存储桶与目录", "s3://bucket/folder", &f.address)
			widgets.Input(c, "服务端点", "AWS 可留空，R2、MinIO 填写服务地址", &f.endpoint)
		}
		widgets.Input(c, "区域", "默认 us-east-1，R2 使用 auto", &f.region)
		widgets.Checked(c, "使用路径式访问", &f.pathStyle)
		widgets.Input(c, "访问密钥 ID", "Access Key ID", &f.user)
		widgets.Input(c, "访问密钥", "Secret Access Key", &f.password).Password()
	case "GitHub":
		if !f.keepAddress {
			widgets.Input(c, "私有仓库与目录", "owner/repo 或 owner/repo/folder", &f.address)
		}
		widgets.Input(c, "分支", "留空使用默认分支", &f.branch)
		widgets.Input(c, "访问令牌", "需要此仓库的 Contents 读写权限", &f.password).Password()
	case "Azure":
		if !f.keepAddress {
			widgets.Input(c, "容器地址", "https://account.blob.core.windows.net/container", &f.address)
		}
		widgets.Input(c, "SAS 或账户密钥", "也可在这里粘贴完整的容器 SAS 链接", &f.password).Password()
		return
	}
	label := "高级设置"
	if *advanced {
		label = "收起高级设置"
	}
	widgets.Button(c, label, false, func() { *advanced = !*advanced }).MarginTop(8)
	if *advanced {
		if f.kind == "GitHub" {
			widgets.Input(c, "提交者姓名", davsync.DefaultCommitName, &f.gitName)
			widgets.Input(c, "提交者邮箱", davsync.DefaultCommitEmail, &f.gitEmail)
		} else {
			widgets.Input(c, "User-Agent", "服务端指定时填写", &f.userAgent)
		}
	}
}

func (f *syncForm) scope(c *ui.Context, temporary, loginLocked bool) {
	widgets.SectionLabel(c, "同步范围")
	check := func(label string, value *bool) ui.Element {
		return widgets.Checked(c, label, value).MarginTop(9).MarginBottom(5)
	}
	check("供应商与路由组", &f.providers)
	if f.providers {
		check("供应商设置仅保留在本机", &f.localProviderSettings).MarginLeft(22)
	}
	check("偏好设置（不含本机设置）", &f.preferences)
	check("配置方案", &f.profiles)
	check("Agent 配置", &f.agents)
	check("Agent 自有设置文件", &f.agentFiles)
	check("资源库", &f.library)
	if f.library {
		backupLibraryChecks(c, &f.skills, &f.mcp)
	}
	check("记忆", &f.memory)
	if !temporary {
		check("用量历史", &f.usage)
		if f.usage {
			check("包含脱敏后的会话标题", &f.titles).MarginLeft(22)
		}
		check("作品页面及历史版本", &f.pages)
	}
	widgets.SectionLabel(c, "敏感数据")
	if temporary {
		check("比较密钥", &f.keys)
	} else {
		check("上传时包含密钥", &f.keys)
	}
	check("订阅账号与插件登录状态", &f.signIns).Disabled(loginLocked)
	if loginLocked {
		widgets.Paragraph(c, "在「隐私与安全」开启「发现订阅账号」后可用。")
	}
}
