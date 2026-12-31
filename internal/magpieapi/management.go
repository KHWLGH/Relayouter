package magpieapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Only native callers reach these writes. Plugin frames use their own
// bridge and the GUI handler's permission checks.
func localChange(ctx context.Context, apply func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer provider.Hold()()
	defer filememo.Hold()()
	defer provider.Changed()
	provider.UserAsked()
	err := apply()
	if canceled := ctx.Err(); canceled != nil {
		return canceled
	}
	if err != nil {
		return managementError(err)
	}
	return nil
}

var (
	pageStart = lazyre.New(`(?i)<(!doctype|html|head|body)\b`)
	pageTitle = lazyre.New(`(?is)<title[^>]*>(.*?)</title>`)
)

// Match the desktop's bad-request response, including proxy diagnostics.
// A warm-up can receive a proxy's HTML page in place of a vendor error.
func managementError(err error) error {
	msg := err.Error()
	out := map[string]string{"error": msg}
	var why *netproxy.Why
	if errors.As(err, &why) {
		out["code"], out["why"], out["addr"] = "proxy_why", why.Why, why.Addr
		out["was"], out["now"] = why.Was, why.Now
		if why.Err != nil {
			out["detail"] = why.Err.Error()
		}
	}
	if at := pageStart.FindStringIndex(msg); at != nil {
		before := []rune(strings.TrimRight(strings.TrimSpace(msg[:at[0]]), ":：—- "))
		what := string(before[:min(len(before), 160)])
		if m := pageTitle.FindStringSubmatch(msg[at[0]:]); m != nil {
			title := strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
			if what != "" && title != "" {
				what += ": "
			}
			what += title
		}
		if what == "" {
			what = "a web page"
		}
		out["error"] = "A proxy in front of magpie answered, not magpie (" + what + ")"
		out["said"], out["what"] = "A proxy in front of magpie answered, not magpie ({what})", what
	}
	body, _ := json.Marshal(out)
	return fmt.Errorf("本机接口 (400) %s", body)
}

func (c Client) WarmNow(ctx context.Context, agent, user string) error {
	if c.Handler != nil {
		return c.Call(ctx, "warm-now", nil, map[string]string{"agent": agent, "user": user}, nil)
	}
	return localChange(ctx, func() error { return provider.WarmNow(ctx, agent, user) })
}

// SetProviderCheckin takes the quota card's CheckinBy. WorkBuddy's original
// cards use "", while relay and plugin cards include a provider after ':'.
func (c Client) SetProviderCheckin(ctx context.Context, by string, on bool) error {
	kind, id, _ := strings.Cut(settings.CheckinKey(by), ":")
	if c.Handler != nil {
		return c.Call(ctx, "settings/"+kind+"-checkin", nil, map[string]any{"provider": id, "on": on}, nil)
	}
	return localChange(ctx, func() error { return setProviderCheckin(kind, id, on) })
}

func setProviderCheckin(kind, id string, on bool) error {
	if kind == "relay" {
		return provider.SetRelayCheckin(id, on)
	}
	if kind == "plugin" && id == "" {
		return errors.New("no provider")
	}
	return settings.Edit(func(s *settings.Settings) error {
		switch kind {
		case "workbuddy":
			s.WorkBuddyCheckin = on
		case "trae":
			s.TraeCheckin = on
		case "minimax":
			s.MiniMaxCheckin = on
		case "qoder":
			s.QoderCheckin = on
		case "plugin":
			// An explicit false overrides the built-in provider's default.
			if s.PluginCheckins == nil {
				s.PluginCheckins = make(map[string]bool)
			}
			s.PluginCheckins[id] = on
		default:
			return fmt.Errorf("unknown check-in provider %q", kind)
		}
		return nil
	})
}

func (c Client) SetAccountCheckin(ctx context.Context, key string, on bool) error {
	if c.Handler != nil {
		return c.Call(ctx, "settings/checkin-account", nil, map[string]any{"key": key, "on": on}, nil)
	}
	return localChange(ctx, func() error { return setAccountCheckin(key, on) })
}

func setAccountCheckin(key string, on bool) error {
	if key == "" {
		return errors.New("no account")
	}
	return settings.EditCheckinOff(func(off []string) []string {
		off = slices.DeleteFunc(off, func(k string) bool { return k == key })
		if !on {
			off = append(off, key)
		}
		return off
	})
}

// Keep the original Client.Call inputs for callers still posting JSON.
// Match only the actions removed from the native build's GUI mux.
func managementPost(ctx context.Context, path string, data []byte) (bool, error) {
	var input any
	var apply func() error
	switch path {
	case "usage/arrange":
		in := new(usageArrangement)
		input, apply = in, in.save
	case "warm-now":
		in := new(struct{ Agent, User string })
		input = in
		apply = func() error { return provider.WarmNow(ctx, in.Agent, in.User) }
	case "settings/checkin-account":
		in := new(struct {
			Key string
			On  bool
		})
		input = in
		apply = func() error { return setAccountCheckin(in.Key, in.On) }
	case "settings/workbuddy-checkin", "settings/trae-checkin", "settings/minimax-checkin", "settings/qoder-checkin":
		in := new(struct{ On bool })
		input = in
		kind := strings.TrimSuffix(strings.TrimPrefix(path, "settings/"), "-checkin")
		apply = func() error { return setProviderCheckin(kind, "", in.On) }
	case "settings/relay-checkin", "settings/plugin-checkin":
		in := new(struct {
			Provider string
			On       bool
		})
		input = in
		kind := strings.TrimSuffix(strings.TrimPrefix(path, "settings/"), "-checkin")
		apply = func() error { return setProviderCheckin(kind, in.Provider, in.On) }
	default:
		return false, nil
	}
	return true, localChange(ctx, func() error {
		if err := json.Unmarshal(data, input); err != nil {
			return err
		}
		return apply()
	})
}
