package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (p *mcpAccounts) oauthRows(c *ui.Context, d *Library) {
	widgets.SectionLabel(c, "OAuth 登录")
	if p.otherURL {
		widgets.Paragraph(c, "同名服务的登录记录属于其他地址。登录此地址将替换原有记录。")
	} else if len(p.signIns) > 0 {
		widgets.Paragraph(c, "网关使用当前 OAuth 账号的令牌覆盖 Authorization。其他请求头仍然生效。")
		if p.retryAt > 0 {
			widgets.KeyValue(c, "下次尝试续期", time.UnixMilli(p.retryAt).Local().Format("01/02 15:04"))
		}
		for i, a := range p.signIns {
			label := widgets.Fallback(a.Label, fmt.Sprintf("账号 %d", i+1))
			p.oauthRow(c, d, a, label)
		}
		widgets.LinkRow(c, "重新登录", "更新当前账号的授权", func() { p.login(d, false) })
		widgets.LinkRow(c, "添加 OAuth 账号", "保留原账号并切换到新账号", func() { p.login(d, true) })
		widgets.LinkRow(c, "注销全部账号", "清除此服务的 OAuth 登录", func() {
			p.confirm(d, "注销全部 OAuth 账号", "全部注销", "将清除此服务在本机的全部 OAuth 登录凭据，恢复使用服务地址和已选请求头。", func() error {
				return mcpAccountResult(nil, library.SignOutServer(p.name))
			})
		})
	} else {
		widgets.KeyValue(c, "登录状态", "未登录")
	}
	if p.otherURL || len(p.signIns) == 0 {
		widgets.LinkRow(c, "登录", "在浏览器中授权", func() { p.login(d, false) })
	}
	app := "自动注册"
	if p.hasApp {
		app = "已配置自有应用"
	}
	widgets.LinkRow(c, "OAuth 应用", app, func() { p.oauthApp(d) })
}

func (p *mcpAccounts) oauthRow(c *ui.Context, d *Library, a mcpauth.Account, label string) {
	use := func() {
		p.confirm(d, "切换 OAuth 账号", "切换", "网关将使用「"+label+"」访问服务。", func() error {
			return mcpAccountResult(nil, library.UseSignIn(p.name, a.ID))
		})
	}
	remove := func() {
		note := "将清除本机保存的「" + label + "」登录凭据。"
		if len(p.signIns) == 1 {
			note += "这是最后一个账号，服务将退出 OAuth 登录。"
		} else if a.Active {
			note += "将启用剩余账号中最早登录的一个。"
		}
		p.confirm(d, "移除 OAuth 账号", "移除", note, func() error {
			return mcpAccountResult(nil, library.RemoveSignIn(p.name, a.ID))
		})
	}
	mcpAccountRow(c.Key("oauth"+a.ID), label, a.Active, a.Dead, use, remove)
}

func (p *mcpAccounts) login(d *Library, add bool) {
	var label string
	form := &core.Sheet{Back: true, Title: "登录 " + p.name, Submit: "开始登录"}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "授权后，已分配的 Agent 将通过网关共用此登录。若服务拒绝客户端注册，Magpie 可能将服务改为直连并同步分配。")
		switch {
		case add || len(p.signIns) == 0:
			widgets.Input(c, "账号名称", "选填，最多 60 个字符", &label)
		case p.otherURL:
			widgets.Paragraph(c, "登录成功将替换同名服务在旧地址的全部 OAuth 登录记录。")
		case len(p.signIns) > 0:
			widgets.Paragraph(c, "登录成功将替换当前账号的授权，保留其他账号。")
		}
	}
	form.SubmitLocal = func() {
		name := strings.TrimSpace(label)
		if err := p.checkLabel(name, true); err != nil {
			form.Issue = err.Error()
			return
		}
		d.Host.Prepare(form.Title, func(ctx context.Context) (*core.Sheet, error) {
			st, err := p.startLogin(ctx, add || name != "", name)
			if errors.Is(err, mcpauth.ErrClientRefused) {
				// refusedAt may have saved HubDirect even though login failed.
				return &core.Sheet{Title: form.Title, Opened: d.refreshMCPAccounts, Body: func(c *ui.Context) {
					widgets.Paragraph(c, "服务拒绝此 OAuth 客户端。请检查直连设置，并从各 Agent 登录。")
				}}, nil
			}
			if err != nil {
				return nil, err
			}
			return p.authorization(d, ctx, st), nil
		})
	}
	d.Host.PromptSheet(form)
}

func (p *mcpAccounts) startLogin(ctx context.Context, add bool, label string) (mcpauth.State, error) {
	if !p.http || add && p.otherURL {
		return mcpauth.State{}, core.ErrChanged
	}
	if err := p.current(ctx); err != nil {
		return mcpauth.State{}, err
	}
	var st mcpauth.State
	var err error
	if add {
		st, err = library.SignInServerAccount(ctx, p.name, label)
	} else {
		st, err = library.SignInServer(ctx, p.name)
	}
	if err != nil {
		return mcpauth.State{}, mcpLoginError(err)
	}
	// Discovery and dynamic registration can take up to 30 seconds.
	if err := p.current(ctx); err != nil {
		mcpauth.Cancel(st.ID)
		return mcpauth.State{}, err
	}
	if mcpLoginHost(st.URL) == "" {
		mcpauth.Cancel(st.ID)
		return mcpauth.State{}, errors.New("授权网址无效，请检查 OAuth 服务配置")
	}
	return st, nil
}

// Discovery errors can include URLs, query parameters and server responses.
func mcpLoginError(err error) error {
	switch {
	case errors.Is(err, mcpauth.ErrClientRefused):
		return mcpauth.ErrClientRefused
	case errors.Is(err, mcpauth.ErrNoRegistration):
		return errors.New("服务不支持自动注册，请先配置 OAuth 应用")
	case errors.Is(err, mcpauth.ErrNoSignIn):
		return errors.New("未发现 OAuth 登录入口，请检查服务地址或配置请求头")
	case errors.Is(err, mcpauth.ErrLabelUsed):
		return errors.New("此 OAuth 账号名称已使用")
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("连接授权服务超时")
	}
	return errors.New("无法开始 OAuth 登录，请检查服务地址、网络和回调端口")
}

func mcpLoginHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !mcpauth.WebURL(u) || u.User != nil || u.Hostname() == "" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return u.Host
	}
	if u.Scheme == "https" {
		return u.Host
	}
	return ""
}

// The browser callback finishes outside Sheet.Apply, so the desktop's
// normal post-save invalidation does not run.
func (d *Library) refreshMCPAccounts() {
	if host, ok := d.Host.(interface {
		InvalidateRelated()
		FetchSection(bool)
	}); ok {
		host.InvalidateRelated()
		host.FetchSection(true)
		return
	}
	d.Shelf.Stale = true
}

func (p *mcpAccounts) authorization(d *Library, parent context.Context, st mcpauth.State) *core.Sheet {
	// Prepare owns discovery, but Magpie's callback listener survives its
	// request context. Cancel it even if this sheet never reaches Opened.
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(parent, func() { mcpauth.Cancel(st.ID) })
	var callback string
	sending := false
	form := &core.Sheet{Title: "登录 " + st.Server}
	form.Dismiss = func() {
		callback = ""
		cancel()
		stop()
		mcpauth.Cancel(st.ID)
	}
	host := mcpLoginHost(st.URL)
	open := func() {
		if host == "" || ctx.Err() != nil {
			return
		}
		if err := mygo.Shell.OpenExternal(st.URL); err != nil {
			form.Issue = "浏览器打开失败，请复制授权地址后手动打开"
		}
	}
	finish := func(state string) {
		if ctx.Err() != nil {
			return
		}
		d.Host.PromptSheet(nil)
		switch state {
		case "done":
			d.refreshMCPAccounts()
			d.Tell("已登录 " + st.Server)
		case "canceled":
			d.Tell("已取消登录")
		default:
			d.Tell("授权失败或已超时，请重新登录")
		}
	}
	form.Opened = func() {
		if ctx.Err() != nil {
			return
		}
		now, ok := mcpauth.Progress(st.ID)
		if !ok || now.State != "waiting" {
			finish(now.State)
			return
		}
		if !settings.Ref().SignInLinkOnly {
			open()
		}
		go func() {
			tick := time.NewTicker(500 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					next, ok := mcpauth.Progress(st.ID)
					if !ok || next.State != "waiting" {
						if ctx.Err() == nil {
							d.Win.Update(func() { finish(next.State) })
						}
						return
					}
				}
			}
		}()
	}
	submit := func() {
		raw := strings.TrimSpace(callback)
		if raw == "" || sending || ctx.Err() != nil {
			return
		}
		sending, callback, form.Issue = true, "", ""
		go func() {
			// Submit validates the loopback port, path and state and may
			// block during token exchange. Never navigate to the pasted URL.
			if err := p.current(ctx); err != nil {
				mcpauth.Cancel(st.ID)
				return
			}
			err := mcpauth.Submit(st.ID, raw)
			if err != nil && ctx.Err() == nil {
				d.Win.Update(func() {
					if ctx.Err() == nil {
						sending = false
						form.Issue = "回调未完成，请粘贴本次登录的完整回调地址"
					}
				})
			}
		}()
	}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "等待浏览器完成授权。关闭面板将取消本次登录。")
		widgets.KeyValue(c, "授权网站", host)
		widgets.Row(c, 48).Gap(10).Children(func() {
			widgets.Button(c, "打开浏览器", true, open)
			widgets.Button(c, "复制授权地址", false, func() { d.CopyText(st.URL) })
		})
		if st.PasteCallback {
			widgets.Input(c, "回调地址", "浏览器无法返回时，粘贴最终地址", &callback).Password().Disabled(sending).OnSubmit(submit)
			widgets.Button(c, "提交回调", true, submit).MarginTop(12).Disabled(sending || strings.TrimSpace(callback) == "")
		}
	}
	return form
}
