package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The provider ID differs from a plugin's own ID when it shares a name
// with a built-in subscription or a custom endpoint.
type signInTarget struct {
	id, name, site, user string
	plugin               bool
}

var builtInSignIns = []signInTarget{
	{id: "codex", name: "Codex（ChatGPT）"},
	{id: "codex", name: "Codex 设备码登录", site: provider.CodexDeviceSite},
	{id: "claude", name: "Claude Code"},
	{id: "copilot", name: "GitHub Copilot"},
	{id: "gemini", name: "Gemini CLI"},
	{id: provider.ChatGPTAPIID, name: "ChatGPT API"},
}

func loginTargets(plugins []plugin.Provider) []signInTarget {
	var out []signInTarget
	for _, t := range builtInSignIns {
		if !provider.PluginServes(t.id) {
			out = append(out, t)
		}
	}
	for _, p := range plugins {
		if !slices.ContainsFunc(p.Methods, func(m plugin.Method) bool { return m.Type == "oauth" || m.Type == "api" }) {
			continue
		}
		out = append(out, signInTarget{id: provider.PluginID(p.ID), name: widgets.Fallback(p.Name, p.ID), plugin: true})
	}
	return out
}

func (d *Manager) ChooseLogin() {
	d.Host.Prepare("登录订阅", func(ctx context.Context) (*core.Sheet, error) {
		defer provider.Hold()()
		var hidden []widgets.Item
		for _, p := range provider.Hidden() {
			hidden = append(hidden, widgets.Item{ID: p.ID, Name: p.Shown()})
		}
		return d.loginChooser(loginTargets(plugin.Cached()), hidden), ctx.Err()
	})
}

func (d *Manager) loginChooser(targets []signInTarget, hidden []widgets.Item) *core.Sheet {
	query := ""
	first := true
	return &core.Sheet{Title: "登录订阅", Body: func(c *ui.Context) {
		search := widgets.SearchField(c, "登录供应商", &query, "搜索订阅、设备码或插件")
		if first || c.Shortcut(ui.Cmd, ui.KeyF) {
			first = false
			search.Focus()
		}
		match := func(t signInTarget) bool { return widgets.Matches(query, t.name, t.id, t.site) }
		search.OnSubmit(func() {
			if i := slices.IndexFunc(targets, match); i >= 0 {
				d.startSignIn(targets[i])
			}
		})
		count := 0
		for _, p := range hidden {
			if !widgets.Matches(query, p.ID, p.Name) {
				continue
			}
			count++
			widgets.LinkRow(c.Key("恢复 "+p.ID), p.Name, "恢复隐藏的订阅", func() {
				d.Host.Confirm("恢复 "+p.Name, "将此订阅及原有模型选择重新加入供应商列表。", "恢复", func() error {
					return provider.ShowAccount(p.ID)
				})
			})
		}
		for _, t := range targets {
			if !match(t) {
				continue
			}
			count++
			label := t.id
			if t.plugin {
				label = "插件登录 " + label
			}
			widgets.LinkRow(c.Key(t.id+t.site), t.name, label, func() { d.startSignIn(t) })
		}
		if count == 0 {
			widgets.Empty(c, "没有匹配的登录方式")
		}
	}}
}

func (t signInTarget) options() provider.SignInOptions {
	return provider.SignInOptions{Site: t.site, User: t.user, Away: settings.Ref().SignInLinkOnly}
}

func (d *Manager) startSignIn(t signInTarget) {
	d.Host.Prepare("登录 "+t.name, func(ctx context.Context) (*core.Sheet, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !t.plugin && !provider.PluginServes(t.id) {
			if !slices.ContainsFunc(builtInSignIns, func(b signInTarget) bool { return b.id == t.id && b.site == t.site }) {
				return nil, fmt.Errorf("请从 %s 客户端登录后刷新账号列表", t.name)
			}
			st, err := provider.StartSignInWith(t.id, t.options())
			if err != nil {
				return nil, err
			}
			return d.authorization(ctx, t, st), nil
		}
		pp, found := provider.PluginOf(t.id)
		if !found {
			return nil, fmt.Errorf("找不到 %s 的登录插件", t.name)
		}
		var methods []int
		for i, m := range pp.Methods {
			// A key signs a new account in. Only OAuth accepts a renewal target.
			if m.Type == "oauth" || m.Type == "api" && t.user == "" {
				methods = append(methods, i)
			}
		}
		if len(methods) == 0 {
			return nil, fmt.Errorf("此插件没有适用的授权方式，请从供应商页面添加新账号")
		}
		if len(methods) == 1 {
			return d.pluginStep(ctx, t, pp, methods[0], map[string]string{})
		}
		return &core.Sheet{Title: "登录 " + t.name, Body: func(c *ui.Context) {
			for _, i := range methods {
				m := pp.Methods[i]
				label := pluginText(m.Labels, widgets.Fallback(m.Label, m.Type))
				widgets.LinkRow(c.Key(i), label, m.Type, func() {
					d.Host.Prepare("登录 "+t.name, func(ctx context.Context) (*core.Sheet, error) {
						return d.pluginStep(ctx, t, pp, i, map[string]string{})
					})
				})
			}
		}}, nil
	})
}

func pluginText(labels map[string]string, fallback string) string {
	return i18n.Localized(labels, fallback)
}

// Recheck the chosen method before forwarding any entered fields to a
// plugin. An update can reorder methods or replace a plugin while editing.
func (t signInTarget) checkMethod(pp plugin.Provider, method int) error {
	now, ok := provider.PluginOf(t.id)
	if !ok || now.ID != pp.ID || now.Spec != pp.Spec || method < 0 || method >= len(now.Methods) || method >= len(pp.Methods) {
		return core.ErrChanged
	}
	a, b := now.Methods[method], pp.Methods[method]
	if a.Type != b.Type || a.Label != b.Label || a.NoKey() != b.NoKey() {
		return core.ErrChanged
	}
	return nil
}

func (d *Manager) pluginStep(ctx context.Context, t signInTarget, pp plugin.Provider, method int, answers map[string]string) (*core.Sheet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := t.checkMethod(pp, method); err != nil {
		return nil, err
	}
	q, err := plugin.NextPrompt(ctx, pp.ID, method, answers)
	if err != nil {
		return nil, err
	}
	if q == nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if pp.Methods[method].Type == "api" {
			return d.pluginKey(t, pp, method, answers), nil
		}
		// NextPrompt can wait on the plugin host. Recheck the selected
		// method before starting the OAuth flow.
		if err := t.checkMethod(pp, method); err != nil {
			return nil, err
		}
		st, err := provider.StartPluginSignInWith(pp.ID, method, answers, t.options())
		if err != nil {
			return nil, err
		}
		return d.authorization(ctx, t, st), nil
	}
	if _, asked := answers[q.Key]; asked {
		return nil, fmt.Errorf("插件重复请求同一个登录字段，请重新授权")
	}
	title := pluginText(q.Messages, q.Message)
	value := ""
	var options []widgets.NamedValue
	for _, opt := range q.Options {
		options = append(options, widgets.NamedValue{Value: opt.Value, Name: pluginText(opt.Labels, opt.Label)})
	}
	if len(options) > 0 {
		value = options[0].Value
	}
	initial := value
	return &core.Sheet{Title: "登录 " + t.name, Submit: "继续", Transient: true, Dirty: func() bool {
		return strings.TrimSpace(value) != strings.TrimSpace(initial)
	}, Body: func(c *ui.Context) {
		if len(options) > 0 {
			widgets.NamedChoice(c, title, &value, options)
			return
		}
		field := widgets.Input(c, title, q.Placeholder, &value)
		if q.Type == "password" {
			field.Password()
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if err := t.checkMethod(pp, method); err != nil {
			return "", err
		}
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
		d.Host.Prepare("登录 "+t.name, func(ctx context.Context) (*core.Sheet, error) {
			return d.pluginStep(ctx, t, pp, method, answers)
		})
	}}, nil
}

func (d *Manager) pluginKey(t signInTarget, pp plugin.Provider, method int, answers map[string]string) *core.Sheet {
	m := pp.Methods[method]
	var key string
	return &core.Sheet{Title: "登录 " + t.name, Submit: "登录", Dirty: func() bool {
		return strings.TrimSpace(key) != ""
	}, Dismiss: func() { key = "" }, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "插件", pp.Spec)
		if m.NoKey() {
			widgets.Paragraph(c, pluginText(m.Labels, widgets.Fallback(m.Label, t.name)))
		} else {
			widgets.Input(c, "API Key", m.Placeholder, &key).Password()
			d.keysLink(c, pp.KeysURL)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if !m.NoKey() && strings.TrimSpace(key) == "" {
			return "", fmt.Errorf("请输入密钥")
		}
		if err := t.checkMethod(pp, method); err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		return provider.PluginAPIKey(ctx, pp.ID, method, answers, key)
	}, Success: func(id string) {
		d.selectAccount(id, "")
		d.Tell("已登录 " + t.name)
	}}
}
