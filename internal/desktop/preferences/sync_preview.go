package preferences

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func syncFailure(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, davsync.ErrPlanChanged):
		return errors.New("同步配置或差异已变化，请刷新本机状态并重新预览")
	case errors.Is(err, davsync.ErrOff):
		return errors.New("本机同步配置已停用，请刷新本机状态")
	case errors.Is(err, davsync.ErrBusy):
		return errors.New("其他窗口正在同步，请稍后重试")
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("同步服务请求超时")
	case strings.Contains(err.Error(), "passphrase"):
		return errors.New("请检查同步口令是否与服务器备份匹配")
	default:
		// Transport errors can include a signed URL or the server's reply.
		return errors.New("操作失败，请检查本机配置、同步服务和备份文件后重试")
	}
}

func (p *backupPage) previewSync(s syncStatus) {
	p.Host.Prepare("同步预览", func(ctx context.Context) (*core.Sheet, error) {
		if err := s.checkTarget(); err != nil {
			return nil, syncFailure(err)
		}
		plan, err := davsync.Preview(ctx)
		if err != nil {
			return nil, syncFailure(err)
		}
		if err := s.checkTarget(); err != nil {
			return nil, syncFailure(err)
		}
		return p.syncPlanSheet(s, plan), nil
	})
}

// PreviewWith would reuse saved credentials for empty fields. A temporary
// preview is only for an unconfigured machine and never saves a setup.
func temporaryPlan(ctx context.Context, cfg davsync.Config) (davsync.Plan, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return davsync.Plan{}, errors.New("请输入 WebDAV 目录地址，账号和密码请单独填写")
	}
	if cfg.Passphrase == "" || cfg.User != "" && cfg.Password == "" {
		return davsync.Plan{}, errors.New("请填写同步口令和对应的服务密码")
	}
	if cfg.Password == cfg.Passphrase {
		return davsync.Plan{}, errors.New("同步口令必须与服务密码分开设置")
	}
	if _, ok := davsync.Load(); ok {
		return davsync.Plan{}, core.ErrChanged
	}
	plan, err := davsync.PreviewWith(ctx, cfg)
	return plan, syncFailure(err)
}

func (p *backupPage) temporarySyncPreview() {
	var cfg davsync.Config
	var plan davsync.Plan
	p.Host.PromptSheet(&core.Sheet{Title: "临时 WebDAV 预览", Submit: "读取预览", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "本次只读取服务器备份并比较差异。地址、账号、密码和口令仅供这次预览使用。")
		widgets.Input(c, "WebDAV 地址", "https://…", &cfg.URL)
		widgets.Input(c, "用户名", "匿名访问可留空", &cfg.User)
		widgets.Input(c, "服务密码", "匿名访问可留空", &cfg.Password).Password()
		widgets.Input(c, "同步口令", "用于解密服务器备份", &cfg.Passphrase).Password()
		widgets.Checked(c, "比较 Agent 配置", &cfg.Agents)
	}, Apply: func(ctx context.Context) (string, error) {
		cfg.URL = strings.TrimSpace(cfg.URL)
		var err error
		plan, err = temporaryPlan(ctx, cfg)
		return "", err
	}, Dismiss: func() {
		cfg = davsync.Config{}
	}, Success: func(string) {
		p.Host.PromptSheet(p.syncPlanSheet(syncStatus{}, plan))
	}})
}

func (p *backupPage) syncPlanSheet(s syncStatus, plan davsync.Plan) *core.Sheet {
	var conflicts, changed, accept, expired bool
	for _, part := range plan.Parts {
		conflicts = conflicts || part.Replaces
		changed = changed || part.Do == "in" || part.Do == "up"
	}
	changed = changed || plan.Empty || plan.Memory != nil || plan.SignIns > 0 || len(plan.PluginsGone) > 0
	temporary := s.server == ""
	form := &core.Sheet{Title: "同步预览", Body: func(c *ui.Context) {
		if expired {
			widgets.Button(c, "重新预览", true, func() { p.previewSync(s) })
			return
		}
		if temporary {
			widgets.Paragraph(c, "临时 WebDAV 预览，仅比较配置差异。")
		} else {
			widgets.KeyValue(c, s.mode, s.server)
			widgets.Paragraph(c, "同步范围　"+strings.Join(s.scope, "、"))
		}
		if plan.Empty {
			widgets.Paragraph(c, "服务器尚无备份，首次同步将上传本机配置。")
		}
		if !changed {
			widgets.Paragraph(c, "预览范围内的配置一致。")
		}
		for _, part := range plan.Parts {
			drawSyncPart(c, part)
		}
		if m := plan.Memory; m != nil {
			widgets.KeyValue(c, "合并记忆", fmt.Sprintf("带入本机 %d 条 · 上传 %d 条", m.In, m.Up))
		}
		if plan.SignIns > 0 {
			widgets.KeyValue(c, "本机登录状态", fmt.Sprintf("变更 %d 项", plan.SignIns))
		}
		if len(plan.SignInsStay) > 0 {
			widgets.KeyValue(c, "留在其他设备的登录状态", fmt.Sprintf("%d 项", len(plan.SignInsStay)))
		}
		if len(plan.PluginsGone) > 0 {
			widgets.SectionLabel(c, "本机将移除的插件")
			for _, name := range plan.PluginsGone {
				widgets.Paragraph(c, backupName(name))
			}
		}
		if len(s.extras) > 0 {
			widgets.Paragraph(c, "执行时还会按本机设置同步"+strings.Join(s.extras, "、")+"。这些内容未逐项预览。")
		}
		if conflicts && !temporary {
			widgets.Paragraph(c, "Magpie 会尝试在同步目录保存被替换的副本。")
			widgets.Checked(c, "确认按上列方向替换冲突项", &accept)
		}
	}}
	if temporary || !changed && len(s.extras) == 0 || plan.Token == "" {
		return form
	}
	form.Submit = "按预览同步"
	form.Apply = func(ctx context.Context) (string, error) {
		if expired {
			return "", syncFailure(davsync.ErrPlanChanged)
		}
		if conflicts && !accept {
			return "", errors.New("请先核对并确认冲突项的替换方向")
		}
		if err := s.checkTarget(); err != nil {
			return "", syncFailure(err)
		}
		if err := davsync.SyncPreviewed(ctx, plan.Token); err != nil {
			expired = errors.Is(err, davsync.ErrPlanChanged)
			return "", syncFailure(err)
		}
		return "", syncFailure(s.checkTarget())
	}
	form.Success = func(string) {
		p.refreshRestoredData()
		p.refresh()
		p.Tell("已按预览同步，请查看本机同步状态")
	}
	return form
}

func drawSyncPart(c *ui.Context, part davsync.PartPlan) {
	direction := "已一致"
	switch part.Do {
	case "in":
		direction = "服务器 → 本机"
	case "up":
		direction = "本机 → 服务器"
	case "off":
		direction = "未参与同步"
	}
	if part.Replaces {
		direction = "冲突 · " + direction
	}
	widgets.Rule(c)
	widgets.KeyValue(c, syncPartName(part.Part), direction)
	if len(part.Items) == 0 {
		return
	}
	list := ui.Column(c.Key(part.Part)).FillWidth().Shrink(0)
	expanded := ui.Local(list, "展开", func() bool { return false })
	list.Children(func() {
		count := len(part.Items)
		if !*expanded {
			count = min(count, 8)
		}
		for _, item := range part.Items[:count] {
			change := "修改"
			switch item.Change {
			case "removed":
				change = "移除"
			case "added":
				change = "新增"
			}
			name := backupName(widgets.Fallback(item.Name, item.Kind))
			widgets.Row(c, 28).Gap(10).PaddingX(10).Children(func() {
				widgets.Label(c, change, 13, widgets.Body)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)), name)
			})
		}
		if count < len(part.Items) {
			widgets.Button(c, fmt.Sprintf("再显示 %d 项", len(part.Items)-count), false, func() { *expanded = true })
		}
	})
}
