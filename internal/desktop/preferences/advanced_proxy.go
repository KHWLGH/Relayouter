package preferences

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func proxySlots(key string, s *settings.Settings) (active, remembered *string) {
	switch key {
	case "proxy":
		return &s.Proxy, &s.ProxyCustom
	case "pluginProxy":
		return &s.PluginProxy, &s.PluginProxyCustom
	case "syncProxy":
		return &s.SyncProxy, &s.SyncProxyCustom
	}
	panic("unexpected proxy setting")
}

func proxyMode(raw string) string {
	if raw == "" || raw == "direct" || settings.IsProxyRef(raw) {
		return raw
	}
	return "custom"
}

func proxySummary(key, raw string, all []settings.NamedProxy) string {
	switch proxyMode(raw) {
	case "":
		if key == "proxy" {
			return "跟随环境和系统"
		}
		return "跟随上游代理"
	case "direct":
		return "直连"
	case "custom":
		return "自定义地址"
	}
	for i, p := range all {
		if settings.ProxyRef(p.ID) == raw {
			return proxyChoiceName(p, i)
		}
	}
	return "原代理不可用"
}

// Imported labels may themselves contain a login, URL or address. Avoid
// echoing them even in the menu. Show a stable fallback for this snapshot.
func proxyChoiceName(p settings.NamedProxy, index int) string {
	name := strings.TrimSpace(p.Name)
	for _, private := range []string{p.URL, p.User, p.Pass, p.Key, p.HostKey} {
		if private != "" && (name == private || len(private) >= 4 && strings.Contains(name, private)) {
			name = ""
			break
		}
	}
	if name == "" || strings.ContainsAny(name, "@/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 || redact.Scrub(name) != name {
		name = fmt.Sprintf("已保存代理 %d", index+1)
	}
	if p.IsGroup() {
		return i18n.F("%s（代理组，%d 项）", name, len(p.Members))
	}
	if p.IsSSH() {
		return name + "（SSH）"
	}
	return name
}

type proxyLogin struct{ address, user, pass string }

func (p proxyLogin) value() (string, string) {
	raw := strings.TrimSpace(p.address)
	if raw == "" || raw == "direct" || raw == "custom" || settings.IsProxyRef(raw) {
		return "", "请填写代理地址，如 127.0.0.1:7890"
	}
	if settings.IsSSHAddress(raw) {
		return "", "请先将 SSH 服务器添加为已保存的代理"
	}
	if settings.CheckProxy(raw) != nil {
		return "", "请填写 HTTP、HTTPS 或 SOCKS5 代理地址"
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", "请填写代理主机和端口，不要包含路径或查询参数"
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", "端口须为 1 到 65535 之间的整数"
		}
	}
	if p.user != "" || p.pass != "" {
		if u.User != nil {
			return "", "地址已包含登录信息，请勿重复填写"
		}
		if p.user == "" {
			return "", "填写密码时也需要用户名"
		}
		u.User = url.User(p.user)
		if p.pass != "" {
			u.User = url.UserPassword(p.user, p.pass)
		}
		return u.String(), ""
	}
	return raw, ""
}

// Only keep digests in the dialog. Re-read the selected proxy, including its
// group members and login, under the settings lock before accepting it.
func proxyDigest(p settings.NamedProxy, all []settings.NamedProxy) [sha256.Size]byte {
	b, _ := json.Marshal(append(settings.GroupMembers(p, all), p))
	return sha256.Sum256(b)
}

func proxySheet(key string, s *settings.Settings) *core.Sheet {
	active, remembered := proxySlots(key, s)
	before, cache := sha256.Sum256([]byte(*active)), sha256.Sum256([]byte(*remembered))
	parent := sha256.Sum256([]byte(s.Proxy))
	original := proxyMode(*active)
	hasSaved := original == "custom" || *remembered != ""
	parentMode, parentLabel := proxyMode(s.Proxy), proxySummary("proxy", s.Proxy, s.Proxies)
	hint := map[string]string{
		"proxy":       "用于 Magpie 访问上游服务。供应商或账号单独指定的代理优先。默认先读取环境变量，再使用系统代理。",
		"pluginProxy": "用于插件市场、安装包和依赖下载。插件调用模型时仍使用上游或供应商的代理。",
		"syncProxy":   "用于远程同步、备份和相关登录请求。本机备份不使用代理。",
	}[key]
	options := []widgets.NamedValue{{Name: proxySummary(key, "", nil)}, {Value: "direct", Name: "直连"}, {Value: "custom", Name: "自定义地址"}}
	digests := map[string][sha256.Size]byte{}
	for i, p := range s.Proxies {
		ref := settings.ProxyRef(p.ID)
		options = append(options, widgets.NamedValue{Value: ref, Name: proxyChoiceName(p, i)})
		digests[ref] = proxyDigest(p, s.Proxies)
	}
	mode, replace, forget := original, false, false
	login := proxyLogin{}
	manual := func() bool { return mode == "custom" && (!hasSaved || replace) }
	validate := func() string {
		if manual() {
			_, issue := login.value()
			return issue
		}
		if settings.IsProxyRef(mode) {
			if _, ok := digests[mode]; !ok {
				return "原代理已不可用，请重新选择"
			}
		}
		return ""
	}
	dirty := func() bool { return mode != original || manual() || forget && mode != "custom" }
	return &core.Sheet{Dirty: dirty, Validate: validate, Dismiss: func() { login = proxyLogin{} }, Body: func(c *ui.Context) {
		modelHint(c, hint)
		widgets.Label(c, "连接方式", 14, widgets.Body).MarginTop(14).MarginBottom(8)
		title := widgets.NameOf(options, mode)
		if settings.IsProxyRef(mode) && title == mode {
			title = "原代理不可用"
		}
		widgets.PickValue(c, "代理连接方式", "switch", title, mode, options, func(v string) { mode = v; forget = false }).FillWidth()
		ui.Box(c).Height(10)
		switch {
		case manual():
			modelHint(c, "支持 HTTP、HTTPS 和 SOCKS5。仅填主机和端口时使用 HTTP。地址中已有登录信息时，用户名和密码留空。")
			widgets.Input(c, "代理地址", "例如 127.0.0.1:7890", &login.address).Password()
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "用户名", "选填", &login.user).Password() })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "密码", "选填", &login.pass).Password() })
			})
			if value, issue := login.value(); issue == "" {
				u, _ := url.Parse(value)
				auth := "未填写登录信息"
				if u.User != nil {
					auth = "已填写登录信息"
				}
				widgets.Label(c, strings.ToUpper(u.Scheme)+" 代理，"+auth, 13, widgets.Body).MarginTop(10)
			}
			if hasSaved {
				widgets.Button(c, "沿用已保存地址", false, func() { replace = false; login = proxyLogin{} }).MarginTop(14)
			}
		case mode == "custom":
			modelHint(c, "沿用本机保存的自定义地址和登录信息。更换地址时请重新填写所需的凭据。")
			widgets.Button(c, "更换代理地址", false, func() { replace = true }).MarginTop(12)
		default:
			switch {
			case mode == "direct":
				modelHint(c, "直接连接，忽略环境变量和系统代理。")
			case mode == "":
				if key != "proxy" {
					modelHint(c, "当前上游代理为 "+parentLabel)
				}
			default:
				modelHint(c, "使用已保存的代理，共享它的地址和登录信息。")
			}
			if hasSaved {
				widgets.Checked(c, "同时清除上次的自定义地址和登录信息", &forget)
			}
		}
	}, Apply: advancedSave(validate, func(live *settings.Settings) error {
		target, last := proxySlots(key, live)
		if sha256.Sum256([]byte(*target)) != before || sha256.Sum256([]byte(*last)) != cache {
			return core.ErrChanged
		}
		ref := mode
		if mode == "" && key != "proxy" {
			if sha256.Sum256([]byte(live.Proxy)) != parent {
				return core.ErrChanged
			}
			ref = parentMode
		}
		if settings.IsProxyRef(ref) {
			if settings.CheckProxyIn(ref, live.Proxies) != nil {
				return core.ErrChanged
			}
			for _, p := range live.Proxies {
				if settings.ProxyRef(p.ID) == ref && digests[ref] != proxyDigest(p, live.Proxies) {
					return core.ErrChanged
				}
			}
		}
		value := mode
		if manual() {
			value, _ = login.value()
		} else if mode == "custom" {
			value = *last
			if original == "custom" {
				value = *target
			}
			if proxyMode(value) != "custom" {
				return core.ErrChanged
			}
		} else if forget {
			*last = ""
		}
		if settings.CheckProxyIn(value, live.Proxies) != nil {
			return core.ErrChanged
		}
		*target = value
		return nil
	})}
}
