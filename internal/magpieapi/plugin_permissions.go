package magpieapi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// PageOpenURL is the desktop bridge operation, separate from any network
// access by a plugin's host or local service.
const PageOpenURL = "url.open"

// PluginRestrictions stores only revocations. The manifest and Magpie's
// current route checks remain the upper bound on every page and panel.
type PluginRestrictions map[string][]string

func restrictionsPath() string {
	return filepath.Join(settings.Dir(), "relayouter-plugin-permissions.json")
}

// Keep revocations across npm version changes (including unpinning).
// A local copy and a repository with the same package name are independent.
func permissionKey(spec string) string {
	switch {
	case plugin.IsPath(spec):
		return "path:" + plugin.Target(spec)
	case plugin.IsGit(spec):
		return "git:" + plugin.WithoutUser(spec)
	default:
		return "npm:" + plugin.Name(spec)
	}
}

func (r PluginRestrictions) Blocks(spec, permission string) bool {
	return slices.Contains(r[permissionKey(spec)], permission)
}

func ReadPluginRestrictions() (PluginRestrictions, error) {
	data, err := steady.ReadFile(restrictionsPath())
	if errors.Is(err, os.ErrNotExist) {
		return PluginRestrictions{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rules PluginRestrictions
	if json.Unmarshal(data, &rules) != nil || rules == nil {
		return nil, errors.New("本机插件权限文件格式错误")
	}
	for key, denied := range rules {
		if key == "" || denied == nil || slices.Contains(denied, "") {
			return nil, errors.New("本机插件权限记录无效")
		}
	}
	return rules, nil
}

// SetPluginPageAccess changes one preference without modifying the package
// or exposing policy in the plugin's own writable options.
func SetPluginPageAccess(spec, permission string, allow bool) (PluginRestrictions, error) {
	path := restrictionsPath()
	unlock, held := filelock.Lock(path+".lock", filelock.Wait)
	if !held {
		return nil, errors.New("无法锁定本机插件权限文件")
	}
	defer unlock()
	list, err := plugin.LoadChecked()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list.Plugins, func(e plugin.Entry) bool { return e.Spec == spec }) {
		return nil, errors.New("插件已移除，请刷新后重试")
	}
	window, _ := plugin.Window(plugin.Target(spec))
	if window == nil || permission != PageOpenURL && !slices.Contains(window.Reads, permission) {
		return nil, errors.New("插件页面权限已变更，请刷新后重试")
	}
	rules, err := ReadPluginRestrictions()
	if err != nil {
		return nil, err
	}
	key := permissionKey(spec)
	denied := rules[key]
	if allow {
		denied = slices.DeleteFunc(denied, func(name string) bool { return name == permission })
	} else if !slices.Contains(denied, permission) {
		denied = append(denied, permission)
	}
	if len(denied) == 0 {
		delete(rules, key)
	} else {
		rules[key] = denied
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	if err := steady.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return nil, err
	}
	return rules, nil
}

// A retained page may outlive a change in another window. Recheck on
// each protected call and fail closed without breaking options or assets.
func (f *PluginFrame) permits(permission string) bool {
	if f.client.Handler != nil {
		return true // injected clients own their policy, as in pageAccess
	}
	rules, err := ReadPluginRestrictions()
	return err == nil && !rules.Blocks(f.page.Spec, permission)
}
