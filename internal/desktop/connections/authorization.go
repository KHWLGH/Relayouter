package connections

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func loginHost(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return ""
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return ""
	}
	return u.Host
}

func (d *Manager) openLoginURL(address string) {
	if loginHost(address) == "" {
		d.Tell("无法打开此授权地址")
		return
	}
	if err := mygo.Shell.OpenExternal(address); err != nil {
		d.Tell("请复制授权地址并在浏览器中打开")
	}
}

func (d *Manager) keysLink(c *ui.Context, address string) {
	if host := loginHost(address); host != "" {
		widgets.LinkRow(c, "创建 API Key", host, func() { d.openLoginURL(address) })
	}
}

func signInComplete(st provider.SignInState) bool {
	return st.State == "done" || st.State == "failed" || st.State == "canceled"
}

func openSignInPage(st provider.SignInState, previous string, linkOnly bool) bool {
	return st.State == "waiting" && !st.Opened && !linkOnly && st.URL != previous && loginHost(st.URL) != ""
}

func currentSignIn(id string) provider.SignInState {
	if st, ok := provider.SignInStatus(id); ok {
		return st
	}
	// Another login can replace the previous session entirely.
	return provider.SignInState{ID: id, State: "canceled"}
}

// A plugin can quote the pasted code or callback in a refusal. Keep the
// diagnostic when safe, without echoing the password field in plain text.
func signInIssue(message, input string, st provider.SignInState) string {
	switch strings.ToLower(strings.TrimSpace(message)) {
	case "access_denied", "authorization_declined":
		return "授权请求被拒绝，请重新登录"
	case "expired_token", "the sign-in timed out; start it again":
		return "授权已超时，请重新登录"
	}
	// The token endpoint's error_description can include the submitted
	// code on its own, even when the browser delivered the callback.
	if refusal, ok := strings.CutPrefix(message, "the sign-in was refused ("); ok {
		switch {
		case strings.HasPrefix(refusal, "429)"):
			return "授权请求过于频繁，请稍后重新登录"
		case strings.Contains(refusal, "invalid_grant"):
			return "授权码无效或已过期，请重新登录"
		default:
			return "授权服务器拒绝了请求，请重新登录"
		}
	}
	for _, secret := range []string{strings.TrimSpace(input), st.URL, st.Code} {
		if secret != "" && strings.Contains(message, secret) {
			return "授权信息未被接受，请核对后重试"
		}
	}
	return core.ErrorText(errors.New(message))
}

// The first status may already be terminal (a failed installer or a
// plugin completing synchronously). Only observe pending authorizations.
func watchSignIn(ctx context.Context, initial provider.SignInState, changed func(provider.SignInState)) {
	if signInComplete(initial) {
		return
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	last := initial
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			next := currentSignIn(initial.ID)
			if ctx.Err() != nil {
				return
			}
			if next != last {
				changed(next)
				last = next
			}
			if signInComplete(next) {
				return
			}
		}
	}
}

func (d *Manager) authorization(parent context.Context, target signInTarget, initial provider.SignInState) *core.Sheet {
	ctx, cancel := context.WithCancel(parent)
	// Also release the callback listener if a pending editor is dismissed
	// before its preparation result can be installed in the window.
	context.AfterFunc(ctx, func() { provider.CancelSignIn(initial.ID) })
	form := &core.Sheet{Title: "登录 " + target.name, Dismiss: cancel}
	var st provider.SignInState
	var callback string
	form.Dirty = func() bool { return st.PasteKey && strings.TrimSpace(callback) != "" }
	sending := false
	present := func(next provider.SignInState) {
		if !d.Host.Showing(form) || ctx.Err() != nil {
			return
		}
		previous := ""
		if st.State == "waiting" {
			previous = st.URL
		}
		if openSignInPage(next, previous, settings.Ref().SignInLinkOnly) {
			d.openLoginURL(next.URL)
		}
		if next.Error != "" {
			next.Error = signInIssue(next.Error, callback, next)
		}
		// A plugin can return another page after the first callback.
		if previous != next.URL || signInComplete(next) {
			callback, form.Issue = "", ""
		}
		st = next
		if !signInComplete(st) {
			return
		}
		sending = false
		if st.State == "done" {
			d.Host.PromptSheet(nil)
			d.signedIn(target, st)
			return
		}
		form.Submit = "重新登录"
		form.SubmitLocal = func() { d.startSignIn(target) }
	}
	form.Opened = func() {
		// The browser or a plugin may have finished while Prepare was
		// waiting for the UI thread. Never open an obsolete login URL.
		first := initial
		if !signInComplete(first) {
			first = currentSignIn(first.ID)
		}
		present(first)
		if ctx.Err() != nil || signInComplete(first) {
			return
		}
		go watchSignIn(ctx, first, func(next provider.SignInState) {
			d.Win.Update(func() { present(next) })
		})
	}
	submit := func() {
		raw := strings.TrimSpace(callback)
		if raw == "" || sending || ctx.Err() != nil || st.State != "waiting" {
			return
		}
		sending = true
		form.Issue = ""
		page := st.URL
		go func() {
			err := provider.SubmitSignInCallback(initial.ID, raw)
			if ctx.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if ctx.Err() != nil || !d.Host.Showing(form) || signInComplete(st) {
					return
				}
				sending = false
				if st.URL != page {
					return
				}
				if err != nil {
					form.Issue = signInIssue(err.Error(), raw, st)
				} else {
					callback = ""
				}
			})
		}()
	}
	form.Body = func(c *ui.Context) {
		if target.user != "" {
			widgets.KeyValue(c, "续期账号", d.accountName(target.id, target.user, ""))
		}
		switch st.State {
		case "installing":
			widgets.Paragraph(c, "正在安装 "+st.Installing)
			if st.InstallTotal > 0 {
				widgets.KeyValue(c, "下载进度", widgets.Pct(float64(st.InstallDone)/float64(st.InstallTotal)))
			}
		case "failed", "canceled":
			if st.AfterPage {
				widgets.Paragraph(c, "浏览器已返回授权结果，换取账号凭据时失败。")
			}
			reason := "授权已取消"
			if st.State == "failed" {
				reason = "授权失败，请重新登录"
			}
			if st.Error != "" {
				reason = st.Error
			}
			widgets.Paragraph(c, reason)
		case "waiting":
			d.waitingForLogin(c, st, &callback, sending, submit)
		}
		if target.id == "codex" && !target.plugin && (st.CallbackBlocked != "" || st.State == "failed") {
			alternate, label := target, "改用设备码"
			alternate.site, alternate.name = provider.CodexDeviceSite, "Codex 设备码登录"
			if target.site == provider.CodexDeviceSite {
				alternate.site, alternate.name, label = "", "Codex（ChatGPT）", "改用浏览器回调"
			}
			widgets.Button(c, label, false, func() { d.startSignIn(alternate) }).MarginTop(12).Disabled(sending)
		}
	}
	return form
}

func (d *Manager) waitingForLogin(c *ui.Context, st provider.SignInState, callback *string, sending bool, submit func()) {
	switch {
	case st.CallbackBlocked != "":
		why := "已被其他程序占用"
		if st.CallbackBlocked == "reserved" {
			why = "已被 Windows 保留"
		}
		widgets.Paragraph(c, i18n.F("回调端口 %d %s。授权后请复制浏览器地址栏里的完整回调地址，粘贴到下方。", st.CallbackPort, why))
	case st.Code != "":
		widgets.Paragraph(c, "在授权页面输入以下设备码。")
	case st.Instructions == "" && st.URL == "":
		widgets.Paragraph(c, "正在等待授权链接…")
	case st.Instructions == "":
		widgets.Paragraph(c, "等待浏览器完成授权…")
	}
	if st.Instructions != "" {
		widgets.RawParagraph(c, st.Instructions)
	}
	if st.Code != "" {
		widgets.Row(c, 58).Gap(16).Children(func() {
			widgets.Flex(widgets.Label(c, st.Code, 24, widgets.Ink)).Font(widgets.Tokens.Font.Mo).Selectable()
			widgets.Button(c, "复制设备码", false, func() { d.CopyText(st.Code) })
		})
	}
	if host := loginHost(st.URL); host != "" {
		widgets.KeyValue(c, "授权网站", host)
		widgets.Row(c, 48).Gap(10).Children(func() {
			widgets.Button(c, "打开浏览器", true, func() { d.openLoginURL(st.URL) })
			widgets.Button(c, "复制授权地址", false, func() { d.CopyText(st.URL) })
		})
	} else if st.URL != "" {
		widgets.Paragraph(c, "授权地址无效，请检查供应商配置后再试。")
	}
	if !st.PasteCallback && !st.PasteCode && !st.PasteKey {
		return
	}
	title := "回调地址"
	hint := "浏览器无法返回时，粘贴最终地址"
	if st.PasteCode {
		title, hint = "授权码", "粘贴授权页面显示的代码"
	}
	if st.PasteKey {
		d.keysLink(c, st.KeysURL)
		title, hint = "API Key", "粘贴新建的密钥"
	}
	widgets.Input(c, title, hint, callback).Password().Disabled(sending).OnSubmit(submit)
	label := "提交"
	if sending {
		label = "正在验证…"
	}
	widgets.Button(c, label, true, submit).MarginTop(12).Disabled(sending || strings.TrimSpace(*callback) == "")
}

func (d *Manager) signedIn(target signInTarget, st provider.SignInState) {
	message := "已登录 " + target.name
	if st.Again {
		message = "已更新 " + target.name + " 授权"
	}
	if target.user != "" && st.User != "" && !strings.EqualFold(st.User, target.user) {
		message = "登录了另一个账号，原账号仍需授权"
	}
	if st.Error != "" {
		message += "，" + st.Error
	}
	d.Tell(message)
	d.Host.InvalidateRelated()
	if d.Section == "03-Providers" {
		d.selectAccount(widgets.Fallback(st.Agent, target.id), st.User)
	}
	d.Host.FetchSection(true)
}
