package preferences

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/gitaddr"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
)

type backupPart struct {
	name, description string
	selected          *bool
}

func backupName(name string) string {
	if strings.Contains(name, "://") {
		name, _, _ = strings.Cut(name, "?")
		name = gitaddr.WithoutUser(name)
	}
	return redact.Scrub(name)
}

func backupHasKeys(b backup.Bundle, scope *bool) bool {
	if scope != nil {
		return *scope
	}
	return b.Keys
}

// A missing part in an older file is distinct from an empty collection.
func backupParts(b backup.Bundle, parts *backup.Parts) []backupPart {
	var rows []backupPart
	add := func(name, description string, selected *bool) {
		rows = append(rows, backupPart{name, description, selected})
	}
	if b.Providers != nil || b.Groups != nil || b.Searches != nil || b.Plugins != nil || b.Proxies != nil || b.AutoGroups != nil || len(b.Order)+len(b.GroupOrder) > 0 {
		add("供应商与路由组", fmt.Sprintf("%d 个供应商 %d 个组", len(b.Providers), len(b.Groups)), &parts.Providers)
	}
	if b.Settings != nil || b.GatewayKeys != nil {
		add("偏好设置", "不含本机设置", &parts.Settings)
	}
	if len(b.Profiles) > 0 {
		add("配置方案", fmt.Sprintf("%d 份", len(b.Profiles)), &parts.Profiles)
	}
	if len(b.Agents) > 0 {
		add("Agent 配置", fmt.Sprintf("%d 个字段", len(b.Agents)), &parts.Agents)
	}
	if b.AgentFiles != nil && len(*b.AgentFiles) > 0 {
		add("Agent 自有设置文件", fmt.Sprintf("%d 份，按键合并", len(*b.AgentFiles)), &parts.AgentFiles)
	}
	if l := b.Library; l != nil {
		items := []string{fmt.Sprintf("指令集 %d", len(l.Texts))}
		if !l.Leaves(library.PartSkills) {
			items = append(items, fmt.Sprintf("技能 %d", len(l.Skills)))
		}
		if !l.Leaves(library.PartMCP) {
			items = append(items, fmt.Sprintf("MCP %d", len(l.MCP)))
		}
		add("资源库", strings.Join(items, "，"), &parts.Library)
	}
	if b.Memory != nil {
		add("记忆", fmt.Sprintf("%d 条，合并", len(b.Memory.Memories)), &parts.Memory)
	}
	if b.Usage != nil {
		add("用量历史", fmt.Sprintf("%d 次请求，合并", b.Usage.Calls), &parts.Usage)
	}
	if b.SignIns != nil {
		add("登录状态", fmt.Sprintf("%d 个账户，%d 个插件", len(b.SignIns.Logins), len(b.SignIns.Plugins)), &parts.SignIns)
	}
	return rows
}

func (d *Editor) backupImportSheet(name string, bundle backup.Bundle) *core.Sheet {
	return d.modelBackupImportSheet(name, bundle, modelbackup.Records{})
}

func (d *Editor) modelBackupImportSheet(name string, bundle backup.Bundle, records modelbackup.Records) *core.Sheet {
	review, reviewErr := modelbackup.Preview(bundle)
	var details bool
	accountsOff := settings.AccountDiscoveryOff()
	parts := backup.Parts{KeepKeysHere: true}
	rows := backupParts(bundle, &parts)
	if len(records.Providers) > 0 && !slices.ContainsFunc(rows, func(row backupPart) bool { return row.selected == &parts.Providers }) {
		rows = append(rows, backupPart{"供应商与路由组", i18n.T("暂存的自选和规则"), &parts.Providers})
	}
	if (len(records.Agents) > 0 || records.Picker != nil) && !slices.ContainsFunc(rows, func(row backupPart) bool { return row.selected == &parts.Settings }) {
		rows = append(rows, backupPart{"偏好设置", i18n.T("离线列表、收藏和最近使用"), &parts.Settings})
	}
	var skills, mcp *bool
	if !bundle.Library.Leaves(library.PartSkills) {
		skills = new(true)
	}
	if !bundle.Library.Leaves(library.PartMCP) {
		mcp = new(true)
	}
	settingsKeys := backupHasKeys(bundle, bundle.SettingsKeys)
	hasKeys := settingsKeys || backupHasKeys(bundle, bundle.ProvidersKeys) || backupHasKeys(bundle, bundle.LibraryKeys)
	plugins := bundle.NewPlugins()
	install := make([]bool, len(plugins))
	return &core.Sheet{Title: "加密备份预览", Submit: "确认恢复所选内容", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "文件", name)
		widgets.KeyValue(c, "创建时间", bundle.Created.Local().Format(time.DateTime))
		if !records.Empty() {
			widgets.Paragraph(c, "供应商备份含暂存的自选和规则。偏好设置可恢复离线模型列表、收藏和最近使用。")
		}
		if hasKeys {
			widgets.Paragraph(c, "备份包含密钥，所选类别中的密钥可能覆盖本机值。")
		}
		widgets.Paragraph(c, "恢复前会创建本机副本。仅恢复勾选项，同名配置可能被替换。")
		if reviewErr != nil {
			widgets.Paragraph(c, "无法核对本机模型配置，请检查文件后重新预览。")
		}
		for _, row := range rows {
			widgets.Row(c, 40).Gap(8).Children(func() {
				ui.Checkbox(c.Key(row.name), row.selected, i18n.T(row.name)).Disabled(row.selected == &parts.SignIns && accountsOff)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, row.description, 13, widgets.Body)).TextAlign(ui.End), row.description)
			})
			if row.selected == &parts.SignIns && accountsOff {
				loginBackupHint(c)
			}
			if row.selected == &parts.Settings && settingsKeys && bundle.GatewayKeys != nil {
				widgets.KeyValue(c, "网关密钥", fmt.Sprintf("%d 个，随偏好设置恢复", len(*bundle.GatewayKeys)))
				if parts.Settings {
					widgets.Checked(c, "保留本机独有的网关密钥和账户组", &parts.KeepKeysHere).MarginLeft(backupChildInset).MarginTop(4).MarginBottom(10)
				}
			}
			if row.selected == &parts.Library && parts.Library {
				backupLibraryChecks(c, skills, mcp)
			}
			widgets.Rule(c)
		}
		previewModels(c, review, parts, &details)
		if parts.Settings {
			widgets.Paragraph(c, "收藏和最近使用会与本机记录合并，最近使用按备份顺序排在前面。旧备份未包含的记录会保留。")
		}
		if parts.Providers && len(plugins) > 0 {
			widgets.SectionLabel(c, "选择安装的插件")
			for i, spec := range plugins {
				ui.Checkbox(c.Key(i), &install[i], backupName(spec)).MarginTop(10)
			}
		}
		if len(bundle.PluginsLeft) > 0 {
			widgets.KeyValue(c, "导出时留在原机的插件", fmt.Sprint(len(bundle.PluginsLeft)))
		}
	}, Dismiss: func() {
		bundle = backup.Bundle{}
	}, Apply: func(ctx context.Context) (string, error) {
		if !slices.ContainsFunc(rows, func(row backupPart) bool { return *row.selected }) {
			return "", errors.New("请至少选择一项")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if parts.SignIns && settings.AccountDiscoveryOff() {
			return "", errors.New("订阅账号发现已关闭，请取消勾选登录状态后重试")
		}
		b := bundle
		b.Library = b.Library.Leaving(backup.LibraryOff(skills, mcp)...)
		selected := parts
		for i, spec := range plugins {
			if selected.Providers && install[i] {
				selected.Plugins = append(selected.Plugins, spec)
			}
		}
		if reviewErr != nil {
			return "", errors.New("无法核对本机模型配置，请检查文件后重新预览。")
		}
		r, before, err := modelbackup.Restore(b, records, selected, "Relayouter", review)
		if err != nil && before.Name == "" {
			return "", restoreError(err)
		}
		widgets.InvalidateModelPreferences()
		return restoreReport(r, err, before.Name), nil
	}, Success: d.showRestoreReport}
}

// AutoStatus admits only known backup names with a verified bundle. Bind
// the confirmation to the folder, record and exact file the user inspected.
func readAutoFile(dir string, selected backup.AutoBackup) ([]byte, error) {
	v := backup.AutoStatus()
	if v.Dir != dir || !slices.Contains(v.Backups, selected) {
		return nil, core.ErrChanged
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(selected.Name)
}

func (p *backupPage) previewAuto(dir string, selected backup.AutoBackup) {
	p.Host.Prepare("本机快照预览", func(ctx context.Context) (*core.Sheet, error) {
		data, err := readAutoFile(dir, selected)
		if err != nil {
			return nil, err
		}
		var file struct{ Bundle backup.Bundle }
		if json.Unmarshal(data, &file) != nil {
			return nil, errors.New("无法读取备份内容")
		}
		records, err := modelbackup.Snapshot(data)
		if err != nil {
			return nil, err
		}
		review, err := modelbackup.PreviewSnapshot(data)
		if err != nil {
			if errors.Is(err, modelbackup.ErrProviderChanged) {
				return nil, restoreError(err)
			}
			return nil, errors.New("无法读取本机快照或解锁恢复前副本")
		}
		var details bool
		digest := sha256.Sum256(data)
		var parts backup.Parts
		rows := backupParts(file.Bundle, &parts)
		if review.ScopedProviders {
			for i, row := range rows {
				if row.selected == &parts.Providers {
					rows[i].description = fmt.Sprintf("%d 个供应商 %d 个组", review.ProviderCount, len(file.Bundle.Groups))
				}
			}
		}
		// AutoRestore installs every missing plugin. Recheck the list
		// independently of changes to the file itself.
		available := backup.Bundle{Plugins: file.Bundle.Plugins}
		plugins := available.NewPlugins()
		var approve bool
		return &core.Sheet{Title: "本机快照预览", Submit: "恢复此快照", Body: func(c *ui.Context) {
			widgets.KeyValue(c, backupKind(selected), selected.Made.Local().Format(time.DateTime))
			widgets.KeyValue(c, "文件", selected.Name)
			widgets.KeyValue(c, "大小", backupSize(selected.Size))
			widgets.Rule(c)
			for _, row := range rows {
				widgets.KeyValue(c, row.name, row.description)
			}
			previewModels(c, review, backup.All, &details)
			if selected.SignIns {
				widgets.Paragraph(c, "包含加密登录状态。当前口令无法解锁时将跳过该项。")
			}
			widgets.Rule(c)
			if review.ScopedProviders {
				widgets.Paragraph(c, "供应商仅回退上次恢复改动的条目。其他配置按快照恢复，操作前会创建副本。")
			} else {
				widgets.Paragraph(c, "将恢复快照中的全部配置。系统会先创建恢复前副本，可从「快照记录」回退。")
			}
			if len(plugins) > 0 {
				widgets.SectionLabel(c, "需安装的插件")
				for _, name := range plugins {
					widgets.Paragraph(c, backupName(name))
				}
				widgets.Checked(c, "确认安装以上插件", &approve)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			if len(plugins) > 0 && !approve {
				return "", errors.New("请先确认安装列出的插件")
			}
			current, err := readAutoFile(dir, selected)
			if err != nil || sha256.Sum256(current) != digest {
				return "", errors.New("快照已变动，请刷新后重新预览")
			}
			if !slices.Equal(plugins, available.NewPlugins()) {
				return "", errors.New("待安装插件已变动，请重新预览")
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			r, before, err := modelbackup.AutoRestore(dir, selected.Name, "Relayouter", records, review)
			widgets.InvalidateModelPreferences()
			if err != nil && before.Name == "" {
				return "", restoreError(err)
			}
			return restoreReport(r, err, before.Name), nil
		}, Success: func(report string) {
			p.refresh()
			p.showRestoreReport(report)
		}}, ctx.Err()
	})
}

func restoreReport(r backup.Result, err error, before string) string {
	title := "已恢复所选内容"
	if err != nil {
		// Restore writes each part in sequence. Show partial results and
		// invalidate the affected views instead of blindly retrying the write.
		title = "恢复中断，部分内容可能已写入。请检查本机状态后再试。"
	}
	lines := []string{title}
	if before != "" {
		lines = append(lines, "恢复前副本　"+before)
	}
	lines = append(lines, fmt.Sprintf("供应商新增 %d，替换 %d，待补密钥 %d，待登录 %d", r.Added, r.Replaced, len(r.NeedKey), len(r.SignIn)),
		fmt.Sprintf("配置方案 %d，Agent 字段更新 %d，跳过 %d", r.Profiles, r.Agents, len(r.Skipped)))
	if r.Settings {
		lines = append(lines, "偏好设置已恢复")
	}
	if r.Library || len(r.LibraryProblems) > 0 {
		lines = append(lines, fmt.Sprintf("资源库问题 %d 项", len(r.LibraryProblems)))
	}
	if r.Memory {
		lines = append(lines, "记忆已合并")
	}
	if r.Usage != nil {
		lines = append(lines, fmt.Sprintf("新增用量记录 %d 条", *r.Usage))
	}
	if r.AgentFiles != nil {
		lines = append(lines, fmt.Sprintf("Agent 文件更新 %d，问题 %d", len(r.AgentFiles.Written), len(r.AgentFiles.Problems)))
	}
	if r.SignInsLocked {
		lines = append(lines, "登录状态未能解锁，已跳过")
	}
	if s := r.SignIns; s != nil {
		lines = append(lines, fmt.Sprintf("账户新增 %d，更新 %d，保留 %d，需本机登录 %d", s.Added, s.Updated, s.Kept, len(s.Stay)+len(s.Local)))
	}
	if len(r.Plugins)+len(r.PluginErrors)+len(r.PluginsLeft)+len(r.PluginsSkipped) > 0 {
		lines = append(lines, fmt.Sprintf("插件安装 %d，失败 %d，跳过 %d，留在原机 %d", len(r.Plugins), len(r.PluginErrors), len(r.PluginsSkipped), len(r.PluginsLeft)))
	}
	return strings.Join(lines, "\n")
}

// Restores, syncs and their undo operations may install or remove page
// plugins while the user stays in Settings.
func (d *Editor) refreshRestoredData() {
	d.Host.ApplyRestoredSettings()
	core.DiscardData(&d.Plugins)
	d.LoadPluginPages(true)
	d.Host.InvalidateUsage()
}

func (d *Editor) showRestoreReport(info string) {
	d.refreshRestoredData()
	d.Host.PromptSheet(&core.Sheet{Title: "恢复结果", Body: func(c *ui.Context) { widgets.Paragraph(c, info) }})
}
