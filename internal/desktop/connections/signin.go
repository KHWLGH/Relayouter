package connections

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var signIns = []widgets.NamedValue{
	{Value: "codex", Name: "Codex · ChatGPT"}, {Value: "codex:" + provider.CodexDeviceSite, Name: "Codex · 设备码"}, {Value: "claude", Name: "Claude Code"},
	{Value: "copilot", Name: "GitHub Copilot"}, {Value: "gemini", Name: "Gemini CLI"}, {Value: "antigravity", Name: "Antigravity"}, {Value: provider.ChatGPTAPIID, Name: "ChatGPT API"},
}

func (d *Manager) ChooseLogin() {
	d.Host.PromptSheet(&core.Sheet{Title: "登录订阅", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "选择账号类型，使用系统浏览器完成授权。")
		for _, v := range signIns {
			widgets.LinkRow(c, v.Name, "登录", func() { d.startSignIn(v.Value, v.Name, false) })
		}
	}})
}

func (d *Manager) startSignIn(id, name string, isPlugin bool) {
	d.Host.Prepare("登录 "+name, func(ctx context.Context) (*core.Sheet, error) {
		agent, _, _ := strings.Cut(id, ":")
		if !isPlugin && !provider.PluginServes(agent) {
			known := false
			for _, v := range signIns {
				if id == v.Value {
					known = true
					break
				}
			}
			if !known {
				return nil, fmt.Errorf("请从 %s 客户端登录后刷新账号列表", name)
			}
			return d.beginLogin(ctx, name, func() (provider.SignInState, error) { return provider.StartSignIn(id) })
		}
		pp, found := provider.PluginOf(agent)
		if !found {
			return nil, fmt.Errorf("找不到 %s 的登录插件", name)
		}
		var methods []int
		for i, m := range pp.Methods {
			if m.Type == "oauth" {
				methods = append(methods, i)
			}
		}
		if len(methods) == 0 {
			return nil, fmt.Errorf("此插件未提供 OAuth 登录方式")
		}
		if len(methods) == 1 {
			return d.pluginStep(ctx, pp, methods[0], map[string]string{})
		}
		return &core.Sheet{Title: "登录 " + name, Body: func(c *ui.Context) {
			for _, i := range methods {
				m := pp.Methods[i]
				widgets.LinkRow(c, widgets.Fallback(m.Labels["zh-CN"], m.Label), "授权", func() {
					d.Host.Prepare("登录 "+name, func(ctx context.Context) (*core.Sheet, error) { return d.pluginStep(ctx, pp, i, map[string]string{}) })
				})
			}
		}}, nil
	})
}

func (d *Manager) pluginStep(ctx context.Context, pp plugin.Provider, method int, answers map[string]string) (*core.Sheet, error) {
	q, err := plugin.NextPrompt(ctx, pp.ID, method, answers)
	if err != nil {
		return nil, err
	}
	if q == nil {
		return d.beginLogin(ctx, pp.Name, func() (provider.SignInState, error) { return provider.StartPluginSignIn(pp.ID, method, answers) })
	}
	if _, asked := answers[q.Key]; asked {
		return nil, fmt.Errorf("插件重复请求同一个登录字段，请重新授权")
	}
	title := widgets.Fallback(q.Messages["zh-CN"], q.Message)
	value := ""
	var options []widgets.NamedValue
	for _, opt := range q.Options {
		options = append(options, widgets.NamedValue{Value: opt.Value, Name: widgets.Fallback(opt.Labels["zh-CN"], opt.Label)})
	}
	if len(options) > 0 {
		value = options[0].Value
	}
	return &core.Sheet{Title: "登录 " + pp.Name, Submit: "继续", Transient: true, Body: func(c *ui.Context) {
		if len(options) > 0 {
			widgets.NamedChoice(c, title, &value, options)
			return
		}
		field := widgets.Input(c, title, q.Placeholder, &value)
		if q.Type == "password" {
			field.Password()
		}
	}, Apply: func(ctx context.Context) (string, error) {
		msg, err := plugin.Validate(ctx, pp.ID, method, q.Key, value)
		if err != nil {
			return "", err
		}
		if msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return value, nil
	}, Success: func(answer string) {
		answers[q.Key] = answer
		d.Host.Prepare("登录 "+pp.Name, func(ctx context.Context) (*core.Sheet, error) { return d.pluginStep(ctx, pp, method, answers) })
	}}, nil
}

func (d *Manager) openLoginURL(address string) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		d.Tell("无法打开此授权地址")
		return
	}
	if err := mygo.Shell.OpenExternal(address); err != nil {
		d.Tell("请复制授权地址并在浏览器中打开")
	}
}

func (d *Manager) beginLogin(ctx context.Context, name string, start func() (provider.SignInState, error)) (*core.Sheet, error) {
	initial, err := start()
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	st := initial
	callback := ""
	sending := false
	form := &core.Sheet{Title: "登录 " + name, Dismiss: func() { stop(); provider.CancelSignIn(initial.ID) }}
	form.Body = func(c *ui.Context) {
		if st.State == "installing" {
			widgets.Paragraph(c, "正在安装 "+st.Installing)
			if st.InstallTotal > 0 {
				widgets.KeyValue(c, "下载进度", widgets.Pct(float64(st.InstallDone)/float64(st.InstallTotal)))
			}
			return
		}
		if st.State == "failed" || st.State == "canceled" {
			widgets.Paragraph(c, widgets.Fallback(st.Error, "登录已取消"))
			return
		}
		widgets.Paragraph(c, "等待浏览器完成授权…")
		if st.Instructions != "" {
			widgets.Paragraph(c, st.Instructions)
		}
		if st.Code != "" {
			widgets.Row(c, 58).Gap(16).Children(func() {
				widgets.Flex(widgets.Label(c, st.Code, 24, widgets.Ink)).Font(widgets.Tokens.Font.Mo).Selectable()
				widgets.Button(c, "复制设备码", false, func() { d.CopyText(st.Code) })
			})
		}
		if st.URL != "" {
			widgets.Row(c, 48).Gap(10).Children(func() {
				widgets.Button(c, "打开浏览器", true, func() { d.openLoginURL(st.URL) })
				widgets.Button(c, "复制授权地址", false, func() { d.CopyText(st.URL) })
			})
		}
		if st.PasteCallback || st.PasteCode || st.PasteKey {
			title := "如浏览器无法返回，粘贴最终回调地址"
			if st.PasteCode {
				title = "粘贴授权码"
			}
			if st.PasteKey {
				title = "粘贴 API Key"
			}
			widgets.Input(c, title, "", &callback).Password()
			widgets.Button(c, "提交", true, func() {
				raw, id := strings.TrimSpace(callback), st.ID
				sending = true
				form.Issue = ""
				go func() {
					err := provider.SubmitSignInCallback(id, raw)
					if ctx.Err() != nil {
						return
					}
					d.Win.Update(func() {
						if !d.Host.Showing(form) {
							return
						}
						sending = false
						if err != nil {
							form.Issue = core.ErrorText(err)
						} else {
							callback = ""
						}
					})
				}()
			}).MarginTop(12).Disabled(sending || strings.TrimSpace(callback) == "")
		}
	}
	// Start observing only after the preparation result is installed.
	form.Opened = func() {
		if st.URL != "" && !st.Opened {
			d.openLoginURL(st.URL)
		}
		go func() {
			defer stop()
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			prev := initial
			for {
				select {
				case <-ctx.Done():
					provider.CancelSignIn(initial.ID)
					return
				case <-ticker.C:
					next, ok := provider.SignInStatus(initial.ID)
					if !ok {
						next.State = "canceled"
					}
					if next == prev && next.State != "done" {
						continue
					}
					prev = next
					d.Win.Update(func() {
						if !d.Host.Showing(form) {
							return
						}
						if next.URL != "" && st.URL != next.URL && !next.Opened {
							d.openLoginURL(next.URL)
						}
						st = next
						if st.State == "done" {
							d.Host.PromptSheet(nil)
							d.Tell("账号已登录")
							d.Host.InvalidateRelated()
							d.Host.FetchSection(true)
						}
					})
					if next.State == "done" || next.State == "failed" || next.State == "canceled" {
						return
					}
				}
			}
		}()
	}
	return form, nil
}
