//go:build windows && smoke

package backend_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// Exercise real WebView2 assets, the sandboxed bridge and the installed
// plugin list without a package download or external account.
func installTestPage(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	manifest := `{"name":"relayouter-test-page","magpie":{"name":"页面测试","permissions":["providers:list","usage:day"],"page":{"title":"Probe","titles":{"zh":"本机验证"},"file":"index.html"}}}`
	doc := `<!doctype html><meta charset="utf-8"><h1>本机验证</h1><p id="result"></p><script src="_magpie/bridge.js"></script><script src="check.js"></script>`
	script := `(async () => {
	  await magpie.ready
	  const previous = await magpie.options.get()
	  const providers = await magpie.read("providers:list")
	  const day = await magpie.read("usage:day")
	  let refused = false
	  try { await magpie.read("usage:summary") } catch { refused = true }
	  if (!refused || !providers || !day) throw new Error("unexpected plugin permissions")
	  if (previous.seed !== 42) throw new Error("missing initial options")
	  let away = false
	  magpie.onVisibility(async visible => {
	    if (!visible) { away = true; return }
	    if (!away || !(await magpie.options.get()).passed) return
	    // Magpie allows one options write per second.
	    await new Promise(resolve => setTimeout(resolve, 1050))
	    await magpie.options.set({reopened:true})
	  })
	  await magpie.options.set({passed:true})
	  document.getElementById("result").textContent = "已读取供应商并保存选项"
	})()`
	list, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir, Options: map[string]any{"seed": 42}}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{filepath.Join(dir, "package.json"): manifest, filepath.Join(dir, "index.html"): doc, filepath.Join(dir, "check.js"): script, plugin.ListPath(): string(list)} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func (ui *automation) checkPluginPage(previews string) {
	t := ui.t
	ui.search("插件", "插件")
	ui.find("打开插件 本机验证")
	ui.find("插件市场")
	ui.snapshot(previews, "background-plugins.png")
	ui.press(ui.find("打开插件 本机验证"))
	ui.find("关闭面板")
	waitUntil(t, "hidden plugin did not complete the settings and permission checks", func() bool {
		l, err := plugin.LoadNow()
		return err == nil && len(l.Plugins) == 1 && l.Plugins[0].Options["passed"] == true
	})
	ui.hiddenWindows(1)
	ui.press(ui.find("关闭面板"))
	ui.search("本机验证", "本机验证")
	var dir string
	waitUntil(t, "reopened plugin did not read its saved options", func() bool {
		l, err := plugin.LoadNow()
		if err != nil || len(l.Plugins) != 1 {
			return false
		}
		dir = l.Plugins[0].Spec
		return l.Plugins[0].Options["reopened"] == true
	})
	ui.press(ui.find("关闭面板"))
	ui.press(ui.find("启用 本机验证"))
	waitUntil(t, "disabled plugin still listed", func() bool {
		l, err := plugin.LoadNow()
		return err == nil && len(l.Plugins) == 1 && l.Plugins[0].Off && ui.element("打开插件 本机验证") == ""
	})
	ui.press(ui.find("启用 本机验证"))
	ui.find("打开插件 本机验证")
	ui.press(ui.find("卸载 本机验证"))
	ui.press(ui.find("卸载"))
	waitUntil(t, "uninstalled plugin still listed", func() bool {
		l, err := plugin.LoadNow()
		return err == nil && len(l.Plugins) == 0 && ui.element("卸载 本机验证") == ""
	})
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		t.Fatal("uninstall damaged the local source", err)
	}
	// The library builtin contributes two destinations to the native shell.
	// Switching it in the isolated profile must update both immediately.
	for _, node := range ui.nodes() {
		if node.Role == "textField" {
			ui.call("act", map[string]any{"id": node.ID, "action": "focus"}, nil)
			ui.input("text", "library")
			break
		}
	}
	const library = "启用 资源库与作品"
	ui.find("资源库")
	ui.find("作品")
	ui.press(ui.find(library))
	waitUntil(t, "disabled built-in still in navigation", func() bool {
		return ui.element("资源库") == "" && ui.element("作品") == ""
	})
	ui.press(ui.find(library))
	ui.find("资源库")
	ui.find("作品")
	ui.hiddenWindows(1)
}
