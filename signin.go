package main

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
)

var signIns = []namedValue{
	{"codex", "Codex · ChatGPT"}, {"codex:" + provider.CodexDeviceSite, "Codex · 设备码"}, {"claude", "Claude Code"},
	{"copilot", "GitHub Copilot"}, {"gemini", "Gemini CLI"}, {"antigravity", "Antigravity"}, {provider.ChatGPTAPIID, "ChatGPT API"},
}

func (d *desktop) chooseLogin() {
	d.promptSheet(&sheet{title: "登录订阅", body: func(c *ui.Context) {
		paragraph(c, "选择账号类型，使用系统浏览器完成授权。")
		for _, v := range signIns {
			linkRow(c, v.name, "登录", func() { d.startSignIn(v.value, v.name, false) })
		}
	}})
}

func (d *desktop) startSignIn(id, name string, isPlugin bool) {
	d.prepare("登录 "+name, func(ctx context.Context) (*sheet, error) {
		agent, _, _ := strings.Cut(id, ":")
		if !isPlugin && !provider.PluginServes(agent) {
			known := false
			for _, v := range signIns {
				if id == v.value {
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
		return &sheet{title: "登录 " + name, body: func(c *ui.Context) {
			for _, i := range methods {
				m := pp.Methods[i]
				linkRow(c, fallback(m.Labels["zh-CN"], m.Label), "授权", func() {
					d.prepare("登录 "+name, func(ctx context.Context) (*sheet, error) { return d.pluginStep(ctx, pp, i, map[string]string{}) })
				})
			}
		}}, nil
	})
}

func (d *desktop) pluginStep(ctx context.Context, pp plugin.Provider, method int, answers map[string]string) (*sheet, error) {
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
	title := fallback(q.Messages["zh-CN"], q.Message)
	value := ""
	var options []namedValue
	for _, opt := range q.Options {
		options = append(options, namedValue{opt.Value, fallback(opt.Labels["zh-CN"], opt.Label)})
	}
	if len(options) > 0 {
		value = options[0].value
	}
	return &sheet{title: "登录 " + pp.Name, submit: "继续", transient: true, body: func(c *ui.Context) {
		if len(options) > 0 {
			namedChoice(c, title, &value, options)
			return
		}
		field := input(c, title, q.Placeholder, &value)
		if q.Type == "password" {
			field.Password()
		}
	}, apply: func(ctx context.Context) (string, error) {
		msg, err := plugin.Validate(ctx, pp.ID, method, q.Key, value)
		if err != nil {
			return "", err
		}
		if msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return value, nil
	}, success: func(answer string) {
		answers[q.Key] = answer
		d.prepare("登录 "+pp.Name, func(ctx context.Context) (*sheet, error) { return d.pluginStep(ctx, pp, method, answers) })
	}}, nil
}

func (d *desktop) openLoginURL(address string) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		d.tell("无法打开此授权地址")
		return
	}
	if err := mygo.Shell.OpenExternal(address); err != nil {
		d.tell("请复制授权地址并在浏览器中打开")
	}
}

func (d *desktop) beginLogin(ctx context.Context, name string, start func() (provider.SignInState, error)) (*sheet, error) {
	initial, err := start()
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	st := initial
	callback := ""
	sending := false
	form := &sheet{title: "登录 " + name, dismiss: func() { stop(); provider.CancelSignIn(initial.ID) }}
	form.body = func(c *ui.Context) {
		if st.State == "installing" {
			paragraph(c, "正在安装 "+st.Installing)
			if st.InstallTotal > 0 {
				keyValue(c, "下载进度", pct(float64(st.InstallDone)/float64(st.InstallTotal)))
			}
			return
		}
		if st.State == "failed" || st.State == "canceled" {
			paragraph(c, fallback(st.Error, "登录已取消"))
			return
		}
		paragraph(c, "等待浏览器完成授权…")
		if st.Instructions != "" {
			paragraph(c, st.Instructions)
		}
		if st.Code != "" {
			row(c, 58).Gap(16).Children(func() {
				flex(label(c, st.Code, 24, ink)).Font(tokens.Font.Mo).Selectable()
				button(c, "复制设备码", false, func() { d.copyText(st.Code) })
			})
		}
		if st.URL != "" {
			row(c, 48).Gap(10).Children(func() {
				button(c, "打开浏览器", true, func() { d.openLoginURL(st.URL) })
				button(c, "复制授权地址", false, func() { d.copyText(st.URL) })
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
			input(c, title, "", &callback).Password()
			button(c, "提交", true, func() {
				raw, id := strings.TrimSpace(callback), st.ID
				sending = true
				form.issue = ""
				go func() {
					err := provider.SubmitSignInCallback(id, raw)
					if ctx.Err() != nil {
						return
					}
					d.win.Update(func() {
						if d.dialog != form {
							return
						}
						sending = false
						if err != nil {
							form.issue = errorText(err)
						} else {
							callback = ""
						}
					})
				}()
			}).MarginTop(12).Disabled(sending || strings.TrimSpace(callback) == "")
		}
	}
	// Start observing only after the preparation result is installed.
	form.opened = func() {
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
					d.win.Update(func() {
						if d.dialog != form {
							return
						}
						if next.URL != "" && st.URL != next.URL && !next.Opened {
							d.openLoginURL(next.URL)
						}
						st = next
						if st.State == "done" {
							d.promptSheet(nil)
							d.tell("账号已登录")
							d.invalidateRelated()
							d.fetchSection(true)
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
