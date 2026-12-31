package appupdate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// Keep the selection beside the registry its @ids refer to, outside shared
// settings and backup bundles. An explicit empty choice also marks migration.
func proxyPath() string {
	return filepath.Join(settings.Dir(), "relayouter-update-proxy.dat")
}

var errProxyRead = errors.New("无法读取 Relayouter 更新代理，请检查本机配置")

func readProxy(path string) (string, error) {
	if edit.IsLink(path) || edit.IsHardLink(path) {
		return "", errProxyRead
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", os.ErrNotExist
	}
	if err != nil {
		return "", errProxyRead
	}
	plain, err := protectProxy(data, false)
	defer clear(plain)
	if err != nil || len(plain) == 0 || plain[0] != 1 {
		return "", errProxyRead
	}
	return string(plain[1:]), nil
}

func writeProxy(path, choice string) error {
	plain := append([]byte{1}, choice...)
	defer clear(plain)
	data, err := protectProxy(plain, true)
	if err != nil || edit.IsLink(path) || edit.IsHardLink(path) || edit.WritePrivate(path, data) != nil {
		return errors.New("无法保存 Relayouter 更新代理，请检查本机配置和目录权限")
	}
	return nil
}

// A partial file or JSON null must not permanently select a default.
// Import only the active choice, including an empty global override.
func legacyProxy() (string, error) {
	data, err := os.ReadFile(settings.Path())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	defer clear(data)
	var s *settings.Settings
	if err != nil || json.Unmarshal(edit.TrimBOM(data), &s) != nil || s == nil {
		return "", errProxyRead
	}
	return strings.TrimSpace(s.UpdateProxy), nil
}

// LoadProxy returns the raw choice for routing and editing only. Use
// ProxyLabel for display. Never fall back to Magpie on a damaged record.
func LoadProxy() (string, error) {
	choice, err := readProxy(proxyPath())
	if !errors.Is(err, os.ErrNotExist) {
		return choice, err
	}
	err = EditProxy(func(current string) (string, error) {
		choice = current
		return current, nil
	})
	return choice, err
}

// EditProxy serializes migration, changes and referenced proxy deletion.
// Returning the current choice holds the lock without rewriting the file.
func EditProxy(change func(current string) (string, error)) error {
	path := proxyPath()
	unlock, held := filelock.Lock(path+".lock", filelock.Wait)
	if !held {
		return errors.New("无法锁定 Relayouter 更新代理，请稍后重试")
	}
	defer unlock()
	current, err := readProxy(path)
	if errors.Is(err, os.ErrNotExist) {
		current, err = legacyProxy()
		if err != nil {
			return err
		}
		err = writeProxy(path, current)
	}
	if err != nil {
		return err
	}
	next, err := change(current)
	if err != nil || next == current {
		return err
	}
	return writeProxy(path, next)
}

func ProxyLabel() string {
	choice, err := LoadProxy()
	switch {
	case err != nil:
		return "无法读取"
	case choice == "":
		return "跟随全局设置"
	case choice == "direct":
		return "直连"
	case settings.IsProxyRef(choice):
		return "已保存代理"
	default:
		return "自定义地址"
	}
}

func withProxy(ctx context.Context) (context.Context, error) {
	choice, err := LoadProxy()
	if err != nil {
		return ctx, err
	}
	// Keep an empty override empty. netproxy then follows the live global
	// proxy, including its LAN bypass and system proxy rules.
	effective := choice
	var proxies []settings.NamedProxy
	if choice == "" || settings.IsProxyRef(choice) {
		s := settings.RefWhole()
		if s == nil {
			return ctx, errProxyRead
		}
		proxies = s.Proxies
		if choice == "" {
			effective = s.Proxy
		}
	}
	if settings.CheckProxyIn(effective, proxies) != nil {
		return ctx, errors.New("更新代理已不可用，请重新选择代理")
	}
	return netproxy.With(ctx, choice), nil
}
