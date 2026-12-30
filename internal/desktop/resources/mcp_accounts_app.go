package resources

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (p *mcpAccounts) oauthApp(d *Library) {
	var id, secret, port string
	var clearSecret, remove bool
	if p.port != 0 {
		port = strconv.Itoa(p.port)
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "OAuth 应用", Submit: "保存设置", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "保存后将同步资源库分配。下次登录 "+p.name+" 时使用此应用。固定端口的回调地址格式为 http://localhost:端口/callback。")
		hint := "输入客户端 ID"
		if p.hasApp {
			widgets.Checked(c, "移除自有应用，改用自动注册", &remove)
			if remove {
				return
			}
			hint = "留空保留原 ID"
		}
		widgets.Input(c, "客户端 ID", hint, &id).Password()
		hint = "选填"
		if p.hasSecret {
			widgets.Checked(c, "清除已保存的客户端密钥", &clearSecret)
			hint = "留空保留原密钥"
		}
		if !clearSecret {
			widgets.Input(c, "客户端密钥", hint, &secret).Password()
		}
		widgets.Input(c, "回调端口", "留空自动选择", &port)
	}, Dismiss: func() { id, secret = "", "" }, Apply: func(ctx context.Context) (string, error) {
		s, err := mcpAccountServer(ctx, p.lib, p.name)
		if err != nil {
			return "", err
		}
		if s.Transport != "http" || s.Plugin != "" || s.Bridge != "" {
			return "", core.ErrChanged
		}
		var app *library.OAuthApp
		if !remove {
			app, err = mcpOAuthApp(s.OAuth, id, secret, port, clearSecret)
			if err != nil {
				return "", err
			}
			if s.OAuth != nil && *s.OAuth == *app {
				return "OAuth 应用设置未修改", nil
			}
		}
		s.OAuth = app
		return changeResult("已保存 OAuth 应用设置", mcpAccountResult(library.SaveServer(p.name, *s)))
	}, Success: p.saved(d)})
}

func mcpOAuthApp(old *library.OAuthApp, id, secret, port string, clearSecret bool) (*library.OAuthApp, error) {
	app := &library.OAuthApp{ClientID: strings.TrimSpace(id), ClientSecret: strings.TrimSpace(secret)}
	if old != nil && app.ClientID == "" {
		app.ClientID = old.ClientID
	}
	if clearSecret {
		app.ClientSecret = ""
	} else if old != nil && old.ClientSecret != "" && app.ClientSecret == "" {
		if app.ClientID != old.ClientID {
			return nil, errors.New("更换客户端 ID 时，请填写新密钥或清除原密钥")
		}
		app.ClientSecret = old.ClientSecret
	}
	if app.ClientID == "" || strings.ContainsAny(app.ClientID, "\r\n\x00") || strings.ContainsAny(app.ClientSecret, "\r\n\x00") {
		return nil, errors.New("请填写客户端 ID，并确保 ID 和密钥均为单行文本")
	}
	if value := strings.TrimSpace(port); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 65535 {
			return nil, errors.New("回调端口应为 1 到 65535 之间的整数，或留空自动选择")
		}
		app.CallbackPort = n
	}
	return app, nil
}
