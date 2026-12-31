package preferences

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A change of destination requires a fresh selection of sensitive content.
// A full Azure SAS link can specify the container through the password input.
type syncDestination struct {
	address, user, endpoint, region, branch string
	keepAddress, pathStyle                  bool
}

func (f syncForm) target() syncDestination {
	address := strings.TrimSpace(f.address)
	if f.kind == "Azure" && address == "" && strings.Contains(f.password, "://") {
		address, _, _ = strings.Cut(strings.TrimSpace(f.password), "?")
	}
	return syncDestination{address, strings.TrimSpace(f.user), strings.TrimSpace(f.endpoint),
		strings.TrimSpace(f.region), strings.TrimSpace(f.branch), f.keepAddress, f.pathStyle}
}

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
		type serviceDraft struct {
			original, form syncForm
			target         syncDestination
			advanced       bool
		}
		drafts := make(map[string]*serviceDraft, len(syncServices))
		for _, service := range syncServices {
			initial := newSyncForm(cfg, service.Value)
			drafts[service.Value] = &serviceDraft{original: initial, form: initial, target: initial.target()}
		}
		initial := drafts[cfg.Kind()]
		if initial == nil {
			initial = drafts["WebDAV"]
		}
		current := initial
		accountsOff := settings.AccountDiscoveryOff()
		sheet := &core.Sheet{Title: title, Transient: true, Dirty: func() bool {
			if current != initial {
				return true
			}
			for _, draft := range drafts {
				if draft.form != draft.original {
					return true
				}
			}
			return false
		}}
		sheet.Body = func(c *ui.Context) {
			widgets.ChoiceTabs(c, "同步服务", current.form.kind, syncServices, func(kind string) {
				current = drafts[kind]
				sheet.Issue = ""
			}).MarginBottom(12)
			f, selected := &current.form, current.original
			ui.Column(c.Key(f.kind)).FillWidth().Shrink(0).Children(func() {
				switch {
				case temporary:
					backupNote(c, "只读比较配置差异，凭据仅供本次预览。").MarginBottom(0)
				case s.server == "":
					backupNote(c, "默认手动双向同步，预览并确认后执行。").MarginBottom(0)
				case s.kind == f.kind:
					widgets.KeyValue(c, s.mode, "保留原定时设置 "+s.interval)
					backupNote(c, "目标和账号未变时，留空可沿用已有凭据和同步口令。")
				default:
					backupNote(c, "保存后切换服务，原连接信息保留在本机。切换时需填写同步口令。")
					if selected.address != "" || selected.keepAddress {
						backupNote(c, "已载入之前的连接，目标未变时可留空沿用服务凭据。")
					}
				}
				f.connection(c, selected, &current.advanced)
				if target := f.target(); target != current.target {
					current.target = target
					f.keys, f.signIns, f.titles, f.confirmed = false, false, false, false
				}
				changed := current.target != selected.target()
				if changed && (selected.keys || selected.signIns || selected.titles) {
					backupNote(c, "同步目标已更改。请重新选择需要同步的密钥、登录状态和会话标题。").MarginTop(10).MarginBottom(0)
				}
				widgets.Input(c, "同步口令", "用于加密备份，与服务凭据分开设置", &f.passphrase).Password()
				if !temporary {
					widgets.Input(c, "确认同步口令", "再次输入同步口令", &f.repeat).Password()
				}
				f.scope(c, temporary, accountsOff && (changed || !selected.signIns))
				if !temporary {
					widgets.Rule(c)
					ui.Box(c).Height(10)
					backupNote(c, "服务凭据和同步口令将保存在本机。").MarginBottom(0)
					widgets.Checked(c, "确认保存在本机", &f.confirmed).MarginTop(8)
				}
			})
		}
		sheet.Dismiss = func() {
			for _, draft := range drafts {
				*draft = serviceDraft{}
			}
		}
		if temporary {
			var plan davsync.Plan
			sheet.Submit = "读取预览"
			sheet.Apply = func(ctx context.Context) (string, error) {
				result, err := temporaryPlan(ctx, current.form)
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
				return "", current.form.save(s)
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
			backupNote(c, "已隐藏含特殊参数的地址。保存时会原样保留。")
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
		check("供应商设置仅保留在本机", &f.localProviderSettings).MarginLeft(backupChildInset)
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
			check("包含脱敏后的会话标题", &f.titles).MarginLeft(backupChildInset)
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
		loginBackupHint(c)
	}
}
