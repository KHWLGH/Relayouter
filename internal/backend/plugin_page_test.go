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
	manifest := `{"name":"relayouter-test-page","magpie":{"name":"页面测试","permissions":["providers:list"],"page":{"title":"Probe","titles":{"zh":"本机验证"},"file":"index.html"}}}`
	doc := `<!doctype html><meta charset="utf-8"><h1>本机验证</h1><p id="result"></p><script src="_magpie/bridge.js"></script><script src="check.js"></script>`
	script := `(async () => {
	  await magpie.ready
	  const previous = await magpie.options.get()
	  const providers = await magpie.read("providers:list")
	  let refused = false
	  try { await magpie.read("usage:summary") } catch { refused = true }
	  if (!refused || previous.seed !== 42 || !providers) throw new Error("unexpected plugin permissions")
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

func (ui *automation) checkPluginPage() {
	t := ui.t
	ui.search("插件", "插件")
	ui.press(ui.find("打开插件 本机验证"))
	ui.find("关闭面板")
	waitUntil(t, "hidden plugin did not complete the settings and permission checks", func() bool {
		l, err := plugin.LoadNow()
		return err == nil && len(l.Plugins) == 1 && l.Plugins[0].Options["passed"] == true
	})
	ui.hiddenWindows(1)
	ui.press(ui.find("关闭面板"))
	ui.hiddenWindows(1)
}
