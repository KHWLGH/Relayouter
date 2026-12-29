package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func supportsBalance(p provider.Provider) bool {
	return p.Account == nil && !p.IsRemoteMagpie() && p.Key != ""
}

func customBalance(p provider.Provider) bool {
	return p.Preset == "" || p.BalanceURL != "" || provider.TakesBalanceQuery(p)
}

// The form holds only a newly typed token. A blank input keeps the saved
// credential, and a separate switch removes it.
type balanceDraft struct {
	address, field, method, minutes string
	token                           string
	clear, probe                    bool
}

func balanceDraftOf(p *provider.Provider) (balanceDraft, error) {
	if !supportsBalance(*p) {
		return balanceDraft{}, core.ErrChanged
	}
	if !core.PublicEndpoint(p.BalanceURL) || containsCredential(p, p.BalanceURL) {
		return balanceDraft{}, errors.New("余额地址包含私有参数，请在原配置中编辑")
	}
	return balanceDraft{
		address: p.BalanceURL, field: p.BalancePath,
		method:  strings.ToUpper(widgets.Fallback(p.BalanceMethod, "GET")),
		minutes: strconv.Itoa(p.BalanceEvery), probe: !p.NoBalanceProbe,
	}, nil
}

func containsCredential(p *provider.Provider, text string) bool {
	contains := func(secret string) bool {
		return len(secret) >= 4 && strings.Contains(text, secret)
	}
	if contains(p.Key) || contains(p.BalanceToken) {
		return true
	}
	for _, k := range p.Keys {
		if contains(k.Key) {
			return true
		}
	}
	for _, a := range p.KeyBalanceAuth {
		if contains(a.Token) {
			return true
		}
	}
	return false
}

func balanceOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

// Re-resolve just before both testing and saving. Another window can have
// changed which credentials would be sent while this form was open.
func (v balanceDraft) resolve(before *provider.Provider) (*provider.Provider, error) {
	p, err := provider.Find(before.ID)
	if err != nil {
		return nil, err
	}
	if p.ID != before.ID || !supportsBalance(*p) || p.Preset != before.Preset || p.Off != before.Off ||
		addresses(p) != addresses(before) || p.Key != before.Key || !slices.Equal(p.Keys, before.Keys) ||
		!maps.Equal(p.Headers, before.Headers) || !maps.Equal(p.KeyBalanceAuth, before.KeyBalanceAuth) ||
		!reflect.DeepEqual(p.QuotaGroups, before.QuotaGroups) ||
		p.BalanceToken != before.BalanceToken || p.BalanceURL != before.BalanceURL ||
		p.BalancePath != before.BalancePath || p.BalanceMethod != before.BalanceMethod ||
		p.BalanceEvery != before.BalanceEvery || p.NoBalanceProbe != before.NoBalanceProbe {
		return nil, core.ErrChanged
	}
	n, err := strconv.Atoi(strings.TrimSpace(v.minutes))
	if err != nil || n < 0 || n > provider.MaxBalanceEvery {
		return nil, fmt.Errorf("查询间隔应为 0 到 %d 之间的整数", provider.MaxBalanceEvery)
	}
	p.BalanceEvery = n
	token := strings.TrimSpace(v.token)
	if strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("余额令牌应为单行文本")
	}
	switch {
	case v.clear:
		p.BalanceToken = ""
	case token != "":
		p.BalanceToken = token
	}
	if !customBalance(*before) {
		return p, nil
	}
	addr := strings.TrimSpace(v.address)
	if !core.PublicEndpoint(addr) || containsCredential(before, addr) || containsCredential(p, addr) {
		return nil, errors.New("请填写有效的 HTTP 或 HTTPS 地址，密钥和令牌使用独立输入框")
	}
	oldOrigin, newOrigin := balanceDestination(before, before.BalanceURL), balanceDestination(before, addr)
	if oldOrigin != newOrigin {
		if len(p.KeyBalanceAuth) > 0 {
			return nil, errors.New("请先在上游密钥中移除独立余额账号，再更改查询站点")
		}
		if before.BalanceToken != "" && token == "" && !v.clear {
			return nil, errors.New("查询地址已更换站点或协议，请重新输入余额令牌或选择清除")
		}
	}
	p.BalanceURL, p.NoBalanceProbe = addr, !v.probe
	p.BalanceMethod, p.BalancePath = "", ""
	if addr != "" {
		switch v.method {
		case "GET":
		case "POST":
			p.BalanceMethod = "POST"
		default:
			return nil, errors.New("请选择 GET 或 POST")
		}
		p.BalancePath = strings.TrimSpace(v.field)
	}
	return p, nil
}

func balanceDestination(p *provider.Provider, address string) string {
	if strings.TrimSpace(address) != "" {
		return balanceOrigin(address)
	}
	for _, raw := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini} {
		if origin := balanceOrigin(raw); origin != "" {
			return origin
		}
	}
	return p.Host()
}

func (v balanceDraft) save(ctx context.Context, before *provider.Provider) (string, error) {
	p, err := v.resolve(before)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := provider.Save(*p); err != nil {
		return "", errors.New("未能保存余额配置，请检查供应商配置和本机写入权限")
	}
	provider.ForgetBalances()
	return "已保存余额查询", nil
}

func (v balanceDraft) test(ctx context.Context, before *provider.Provider) (string, error) {
	p, err := v.resolve(before)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.BalanceURL == "" && !p.NoBalanceProbe {
		provider.ForgetBalanceProbe(*p)
	}
	// A test is an explicit read. Magpie still enforces the upstream's
	// rate limits and retry delay.
	p.BalanceEvery = 0
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	amount, ok, groups, err := provider.BalanceWithGroups(ctx, *p)
	switch {
	case ctx.Err() == context.Canceled:
		return "", context.Canceled
	case ctx.Err() == context.DeadlineExceeded:
		return "", errors.New("查询超时，请检查接口地址和网络")
	case err != nil:
		// Relay errors can contain the raw response body or headers.
		msg := err.Error()
		switch {
		case strings.Contains(msg, "429"):
			return "", errors.New("接口正在限流，请稍后再试")
		case strings.HasPrefix(msg, "401") || strings.HasPrefix(msg, "403"):
			return "", errors.New("接口拒绝访问，请检查密钥或余额令牌")
		default:
			return "", errors.New("查询失败，请检查请求方式、余额字段和凭据")
		}
	case !ok:
		return "", errors.New("未找到余额接口，可指定查询地址或在密钥中录入手动余额")
	case amount == "" && len(groups) == 0:
		return "", errors.New("查询成功，接口未提供可用余额")
	case containsCredential(p, amount) || len([]rune(amount)) > 120:
		return "", errors.New("返回内容与余额格式不符，请核对余额字段")
	}
	if len(groups) > 0 {
		amount = strings.TrimSpace(fmt.Sprintf("%s   %d 个额度窗口", amount, len(groups)))
	}
	return redact.Scrub(amount), nil
}

// Manual edits need only the local usage log. Query changes can request
// a fresh reading from the edited provider after invalidation.
func (d *Manager) balanceSaved(id string, query bool) func(string) {
	return func(message string) {
		d.Host.InvalidateRelated()
		d.Host.FetchSection(true)
		if query {
			d.Host.FetchQuota(true, &provider.SubscriptionQuota{Provider: id})
		} else {
			d.Host.FetchQuota(false, nil)
		}
		d.Tell(message)
	}
}
