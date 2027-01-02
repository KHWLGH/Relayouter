//go:build windows && smoke

package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"golang.org/x/sys/windows"
)

// Deliver events directly to the hidden MyGo window.
// Only this temporary executable links the automation plugin.
func TestBackgroundUI(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "Relayouter.exe")
	args := []string{"build", "-trimpath", "-ldflags", "-s -w -H=windowsgui", "-o", exe}
	overlay, err := filepath.Abs("../../dist/.magpie/overlay.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(overlay); err != nil {
		t.Fatal("run the desktop test through build.ps1 -Task Background or Smoke", err)
	}
	args = append(args, "-mod=readonly", "-modfile="+filepath.Join(filepath.Dir(overlay), "go.mod"), "-overlay="+overlay)
	build := exec.CommandContext(t.Context(), "go", append(args, "-tags", "nogui,e2e,packedassets,grpcnotrace", "../..")...)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build automation client: %v\n%s", err, out)
	}
	previews := os.Getenv("RELAYOUTER_PREVIEWS")
	if previews != "" {
		var err error
		previews, err = filepath.Abs(previews)
		if err != nil {
			t.Fatal(err)
		}
	}
	root := desktopProfile(t)
	s := settings.Defaults()
	// The automation script below locates controls by their Chinese labels.
	// Keep the fixture deterministic on non-Chinese Windows installations.
	s.Lang = "zh"
	// Automation must stay invisible even with the normal window preference.
	s.OpenInTray = false
	s.AgentOrder = []string{"codex"}
	s.RedactModelOff = true
	// One step right from the default on the tray's effort slider.
	s.ModelEffortOverrides = map[string][]string{"localtest/other": {"high"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	installTestPage(t)
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := port.Addr().String()
	port.Close()
	t.Setenv("MAGPIE_ADDR", addr)
	upstream := automationRelay(t, addr)
	const socket = "ui.sock"
	t.Setenv("MYGO_AUTOMATION", socket)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	cmd := launchDesktop(t, ctx, exe, true)
	var conn net.Conn
	waitUntil(t, "MyGo automation socket did not open", func() bool {
		conn, err = net.DialTimeout("unix", socket, time.Second)
		return err == nil
	})
	defer conn.Close()
	ui := automation{t: t, conn: conn, send: json.NewEncoder(conn), recv: json.NewDecoder(conn)}
	defer func() {
		if t.Failed() && previews != "" && cmd.ProcessState == nil && ui.window != 0 {
			ui.snapshot(previews, "background-failure.png")
		}
	}()
	main := ui.hiddenWindows(1)[0].ID
	ui.window = main
	waitUntil(t, "missing isolated gateway", func() bool { return gatewayAlive(addr, cmd.Process.Pid, "") })
	ui.checkSnapTarget(cmd.Process.Pid, previews)
	ui.checkLanguage(previews)
	ui.checkPluginPage(previews)
	ui.checkWorkspaceNavigation(previews)
	ui.search("codex", "Codex")
	ui.press(ui.find("快捷切换"))
	// Wide layouts show the primary picker inline. In a narrow window
	// the same picker opens from the primary model field.
	if search := ui.element("查找 Agent 模型"); search != "" {
		ui.call("act", map[string]any{"id": search, "action": "focus"}, nil)
		ui.input("text", "localtest/demo")
		ui.find("清除 Agent 模型搜索")
		ui.input("key", "Enter")
	} else {
		ui.press(ui.find("主模型"))
		ui.press(ui.find("选择主模型 localtest/demo"))
	}
	config := filepath.Join(root, "config.toml")
	waitUntil(t, "hidden model assignment did not reach isolated Codex", func() bool {
		model, _ := edit.GetTOMLTop(config, "model")
		return model == "localtest/demo"
	})
	ui.find("断开接入")
	if clear := ui.element("清除 Agent 模型搜索"); clear != "" {
		ui.press(clear)
	}
	ui.hiddenWindows(1)
	ui.snapshot(previews, "background-codex.png")
	checkCodexRoute(t, config, addr, "guardian", "codex-auto-review", "demo")
	ui.checkSubagentRoutes(config, addr, previews)
	ui.checkAgentList(config, addr, previews)
	ui.checkProviderAccess(previews, upstream)
	ui.checkKeyScope(previews, upstream)
	ui.search("codex", "Codex")
	ui.find("断开接入")
	ui.checkAgentVisibility(previews)

	// The palette and the tray's native menu open the same MyGo flyout.
	// Address its own surface explicitly while both windows are hidden.
	ui.search("切换模型", "切换模型")
	ui.window = ui.hiddenWindows(2)[1].ID
	ui.find("搜索 Agent 或当前模型")
	ui.input("text", "codex")
	ui.find("切换模型 codex")
	ui.input("key", "Enter")
	// All models pins the current pick. The provider tab follows Codex's order.
	ui.press(ui.find("Local"))
	ui.find("选择主模型 localtest/demo")
	ui.find("选择主模型 localtest/other")
	var options []string
	for _, node := range ui.nodes() {
		if node.Role == "button" && strings.HasPrefix(node.Label, "选择主模型 localtest/") {
			options = append(options, node.Label)
		}
	}
	if !slices.Equal(options, []string{"选择主模型 localtest/other", "选择主模型 localtest/demo"}) {
		t.Fatalf("tray lost Codex model order: %v", options)
	}
	ui.snapshot(previews, "background-tray.png")
	ui.input("text", "localtest/other")
	ui.find("选择主模型 localtest/other")
	ui.input("key", "Enter")
	ui.find("返回快速面板")
	waitUntil(t, "tray did not update isolated Codex", func() bool {
		model, _ := edit.GetTOMLTop(config, "model")
		return model == "localtest/other"
	})
	ui.hiddenWindows(2)
	if !gatewayAlive(addr, cmd.Process.Pid, "") {
		t.Fatal("switching from the hidden tray lost the gateway")
	}
	checkCodexRoute(t, config, addr, "guardian", "codex-auto-review", "other")
	checkCodexRoute(t, config, addr, "", "localtest/demo", "demo")
	ui.checkTrayEffort(config)
	ui.hiddenWindows(2)
	t.Log("hidden and unfocused: Codex switched to localtest/demo in Agents and localtest/other in the tray")
	ui.window = main
	// Settle the main window after closing the palette.
	ui.find("断开接入")
	ui.input("key", "Ctrl+Q")
	// A hidden window may defer the update queued by the shortcut until
	// another frame. Pump it until the socket closes, then check the exit.
	waitUntil(t, "hidden client did not process quit", func() bool {
		return ui.request("capture", nil, nil) != nil
	})
	if err := cmd.Wait(); err != nil {
		t.Fatal("hidden client exit", err)
	}
	if gateway, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		gateway.Close()
		t.Fatal("listener still open after quitting")
	}
}

// The Windows snap target is a transparent child HWND, separate from the
// painted caption. A screenshot alone cannot detect it covering a dialog.
func (ui *automation) checkSnapTarget(pid int, previews string) {
	ui.t.Helper()
	ui.find("自定义日期")
	user := windows.NewLazySystemDLL("user32.dll")
	hitTest := user.NewProc("SendMessageW")
	style := user.NewProc("GetWindowLongW")
	var snap windows.HWND
	child := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var name [64]uint16
		windows.GetClassName(hwnd, &name[0], int32(len(name)))
		if windows.UTF16ToString(name[:]) == "MyGoCaption" {
			hit, _, _ := hitTest.Call(uintptr(hwnd), 0x84, 0, 0) // WM_NCHITTEST
			if hit == 9 {                                        // HTMAXBUTTON
				snap = hwnd
				return 0
			}
		}
		return 1
	})
	windows.EnumWindows(windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var owner uint32
		windows.GetWindowThreadProcessId(hwnd, &owner)
		if int(owner) == pid {
			windows.EnumChildWindows(hwnd, child, nil)
		}
		return 1
	}), nil)
	if snap == 0 {
		ui.t.Fatal("missing Windows maximize target on the normal caption")
	}
	check := func(want bool) {
		ui.t.Helper()
		// The top-level window stays hidden. Check the child's WS_VISIBLE.
		flags, _, _ := style.Call(uintptr(snap), ^uintptr(15)) // GWL_STYLE
		if (flags&0x10000000 != 0) != want {
			ui.t.Fatalf("Windows snap target active = %v, want %v", !want, want)
		}
	}
	check(true)
	ui.press(ui.find("自定义日期"))
	ui.find("关闭面板")
	check(false)
	ui.snapshot(previews, "background-date-range.png")
	ui.press(ui.find("关闭面板"))
	ui.find("自定义日期")
	check(true)
	ui.input("key", "Ctrl+K")
	ui.find("快速查找输入")
	check(false)
	ui.input("key", "Escape")
	ui.find("快速查找")
	check(true)
}

func (ui *automation) checkWorkspaceNavigation(previews string) {
	ui.t.Helper()
	ui.search("请求记录", "请求记录")
	for _, label := range []string{"用量 概览", "用量 额度", "用量 请求", "用量 会话", "用量 上下文"} {
		ui.find(label)
	}
	if ui.element("请求记录") != "" {
		ui.t.Fatal("request list still has a second navigation entry")
	}
	ui.press(ui.find("用量 概览"))
	ui.press(ui.find("用量 请求"))
	ui.search("本机偏好", "本机偏好")
	ui.find("界面缩放")
	ui.find("登录系统时启动 Relayouter")
	ui.snapshot(previews, "background-local-settings.png")
	ui.press(ui.find("备份与恢复"))
	ui.find("备份设置")
	ui.snapshot(previews, "background-backup.png")
	ui.press(ui.find("关于与更新"))
	ui.press(ui.find("版本历史"))
	ui.press(ui.find("语言 English"))
	ui.snapshot(previews, "background-history.png")
	ui.press(ui.find("关闭面板"))
	ui.press(ui.find("开源许可"))
	ui.find("复制全文")
	ui.snapshot(previews, "background-licenses.png")
	if previews != "" {
		ui.input("key", "F12")
		ui.snapshot(previews, "background-inspector.png")
		ui.input("key", "F12")
	}
	ui.press(ui.find("关闭面板"))
	ui.press(ui.find("运行诊断"))
	ui.find("检查网关")
	ui.press(ui.find("隐私与安全"))
	ui.press(ui.find("网关会话记录"))
	ui.press(ui.find("保留策略"))
	ui.find("保存策略")
	ui.press(ui.find("取消"))
	ui.find("保留策略")
	ui.press(ui.find("关闭面板"))
	ui.checkMasking(previews)
	ui.search("添加供应商", "添加供应商")
	ui.find("快捷填写")
	ui.press(ui.find("提取图标"))
	ui.find("网站或图片地址")
	ui.find("从 API 提取")
	ui.snapshot(previews, "background-provider-icon.png")
	ui.press(ui.find("请求与认证"))
	ui.find("添加额外请求头")
	ui.snapshot(previews, "background-provider-options.png")
	ui.press(ui.find("取消"))
	ui.checkSubagentEditor(previews)
	ui.checkSkillImport(previews)
	ui.checkResourceTrash(previews)
	ui.checkSkillDependencies(previews)
	ui.hiddenWindows(1)
}

func (ui *automation) checkMasking(previews string) {
	ui.t.Helper()
	ui.press(ui.find("请求脱敏"))
	ui.find("自定义规则")
	ui.press(ui.find("本机脱敏模型"))
	ui.find("关闭面板")
	waitUntil(ui.t, "masking models unavailable", func() bool {
		return slices.ContainsFunc(ui.nodes(), func(n uiNode) bool { return n.Label == "AstrLink Guard" })
	})
	ui.snapshot(previews, "background-mask-models.png")
	ui.press(ui.find("关闭面板"))
	ui.press(ui.find("启用脱敏"))
	waitUntil(ui.t, "the empty policy did not enable secret detection", func() bool {
		s, err := settings.LoadChecked()
		return err == nil && s.Redact && !s.MaskingOff && ui.element("启用脱敏") != ""
	})
	ui.press(ui.find("自定义规则"))
	ui.press(ui.find("添加规则"))
	typeIn := func(label, content string) {
		ui.t.Helper()
		ui.call("act", map[string]any{"id": ui.find(label), "action": "focus"}, nil)
		ui.input("text", content)
	}
	typeIn("类型标识", "BUILD")
	typeIn("匹配内容", "demo-local-")
	ui.snapshot(previews, "background-mask-editor.png")
	ui.press(ui.find("保存"))
	waitUntil(ui.t, "custom rule was not saved", func() bool {
		s, err := settings.LoadChecked()
		return err == nil && len(s.RedactRules) == 1 && s.RedactRules[0].Kind == "BUILD" &&
			s.RedactRules[0].Prefix == "demo-local-" && ui.element("启用脱敏") != ""
	})
	ui.press(ui.find("查看测试脱敏"))
	typeIn("待检查文本", "build demo-local-ABCD1234")
	ui.press(ui.find("预览结果"))
	waitUntil(ui.t, "local masking preview did not classify the test value", func() bool {
		return slices.ContainsFunc(ui.nodes(), func(n uiNode) bool { return strings.Contains(n.Label, "替换 1 处") })
	})
	ui.snapshot(previews, "background-mask-test.png")
	ui.press(ui.find("完整检测"))
	ui.press(ui.find("预览结果"))
	waitUntil(ui.t, "gateway preview did not use the saved custom rule", func() bool {
		return slices.ContainsFunc(ui.nodes(), func(n uiNode) bool { return strings.Contains(n.Label, "替换 1 处") })
	})
	ui.press(ui.find("查看脱敏记录"))
	ui.press(ui.find("查看测试脱敏"))
	ui.find("待检查文本")
	if ui.element("清空") != "" || ui.element("预览结果") != "" {
		ui.t.Fatal("sample text survived leaving the local preview")
	}
	ui.press(ui.find("查看脱敏规则"))
	ui.press(ui.find("自定义规则"))
	ui.press(ui.find("移除规则 1"))
	ui.press(ui.find("保存"))
	waitUntil(ui.t, "custom rule still present", func() bool {
		s, err := settings.LoadChecked()
		return err == nil && len(s.RedactRules) == 0 && ui.element("启用脱敏") != ""
	})
	ui.press(ui.find("启用脱敏"))
	waitUntil(ui.t, "turning masking off lost the saved choices", func() bool {
		s, err := settings.LoadChecked()
		return err == nil && s.MaskingOff && s.Redact && ui.element("启用脱敏") != ""
	})
}

// Exercise the actual asynchronous sheet transitions. The draft must
// survive returning from the confirmation and closing must cancel it.
func (ui *automation) checkSkillImport(previews string) {
	ui.t.Helper()
	root := ui.t.TempDir()
	const name = "review-changes"
	body := "---\nname: " + name + "\ndescription: 检查代码变更并整理评审意见\n---\n# Demo\n"
	if err := edit.WritePrivate(filepath.Join(root, "SKILL.md"), []byte(body)); err != nil {
		ui.t.Fatal(err)
	}
	ui.search("安装技能", "安装技能")
	ui.call("act", map[string]any{"id": ui.find("输入资源来源"), "action": "focus"}, nil)
	ui.input("text", root)
	ui.press(ui.find("读取来源"))
	ui.press(ui.find("选择 codex"))
	ui.press(ui.find("全选匹配"))
	ui.press(ui.find("核对所选"))
	ui.find("确认导入")
	ui.press(ui.find("返回上一级"))
	ui.find("核对所选")
	ui.snapshot(previews, "background-skill-import.png")
	ui.press(ui.find("核对所选"))
	ui.find("确认导入")
	if !slices.ContainsFunc(ui.nodes(), func(n uiNode) bool { return slices.Contains(strings.Split(n.Label, "、"), "codex") }) {
		ui.t.Fatal("returning from preview lost the selected Agent")
	}
	ui.press(ui.find("关闭面板"))
	ui.find("同步分配")
	if _, err := os.Lstat(library.SkillPath(name)); !os.IsNotExist(err) {
		ui.t.Fatal("preview changed the library", err)
	}
}

func (ui *automation) checkSkillDependencies(previews string) {
	ui.t.Helper()
	root := ui.t.TempDir()
	const caller, dependency = "review-changes", "check-diff"
	for _, skill := range []struct{ name, description, body string }{
		{caller, "整理评审意见", "Call the Skill tool with 'check-diff'."},
		{dependency, "检查变更范围", "Review the diff."},
	} {
		body := "---\nname: " + skill.name + "\ndescription: " + skill.description + "\n---\n" + skill.body + "\n"
		if err := edit.WritePrivate(filepath.Join(root, "skills", skill.name, "SKILL.md"), []byte(body)); err != nil {
			ui.t.Fatal(err)
		}
	}
	ui.search("安装技能", "安装技能")
	ui.call("act", map[string]any{"id": ui.find("输入资源来源"), "action": "focus"}, nil)
	ui.input("text", root)
	ui.press(ui.find("读取来源"))
	ui.press(ui.find("选择 codex"))
	ui.call("act", map[string]any{"id": ui.find("筛选技能"), "action": "focus"}, nil)
	ui.input("text", caller)
	ui.press(ui.find("全选匹配"))
	ui.press(ui.find("核对所选"))
	ui.press(ui.find("确认导入"))
	ui.find("分配 " + caller)
	if _, err := os.Lstat(library.SkillPath(dependency)); !os.IsNotExist(err) {
		ui.t.Fatal("filtered import installed an unselected dependency", err)
	}
	ui.search(caller+" 依赖", "技能依赖 "+caller)
	ui.find("添加缺失技能")
	ui.snapshot(previews, "background-skill-dependencies.png")
	ui.press(ui.find("添加缺失技能"))
	ui.press(ui.find("确认添加缺失技能"))
	waitUntil(ui.t, "dependency completion did not refresh", func() bool {
		return slices.ContainsFunc(ui.nodes(), func(n uiNode) bool {
			return strings.Contains(n.Label, dependency+" 已有技能，分配齐全")
		})
	})
	ui.press(ui.find("关闭面板"))
	ui.find("分配 " + dependency)
}

func (ui *automation) checkSubagentEditor(previews string) {
	ui.t.Helper()
	const name = "local-reviewer"
	ui.search("新建子智能体", "新建子 Agent")
	for _, field := range []struct{ label, value string }{{"名称", name}, {"说明", "检查代码改动和测试覆盖"}} {
		ui.call("act", map[string]any{"id": ui.find(field.label), "action": "focus"}, nil)
		ui.input("text", field.value)
	}
	ui.press(ui.find("选择 codex"))
	ui.press(ui.find("选择模型"))
	ui.find("选择模型 localtest/demo")
	ui.press(ui.find("关闭面板"))
	ui.find("继续编辑")
	ui.snapshot(previews, "background-unsaved.png")
	ui.press(ui.find("继续编辑"))
	ui.find("选择模型 localtest/demo")
	if ui.element("选择模型 sonnet") != "" {
		ui.t.Fatal("Claude alias was offered to a Codex-only subagent")
	}
	ui.snapshot(previews, "background-subagent-models.png")
	ui.call("act", map[string]any{"id": ui.find("搜索子 Agent 模型"), "action": "focus"}, nil)
	ui.input("text", "other")
	ui.press(ui.find("选择模型 localtest/other"))
	ui.find("选择模型")
	ui.snapshot(previews, "background-subagent-editor.png")
	ui.call("act", map[string]any{"id": ui.find("内容"), "action": "focus"}, nil)
	ui.input("text", "说明影响范围并列出需要补充的测试。")
	ui.input("key", "Ctrl+S")
	ui.find("编辑 " + name)
	path := filepath.Join(os.Getenv("CODEX_HOME"), "agents", name+".toml")
	if actual, ok := edit.GetTOMLTop(path, "model"); !ok || actual != "localtest/other" {
		ui.t.Fatal("role model was not written into the temporary Codex profile", actual)
	}
	ui.search("local-reviewer other", name)
	ui.press(ui.find("选择模型"))
	ui.find("选择模型 localtest/other")
	ui.press(ui.find("返回上一级"))
	ui.press(ui.find("关闭面板"))
}

func (ui *automation) checkResourceTrash(previews string) {
	ui.t.Helper()
	const name = "review-patch"
	const description = "检查本地改动并生成评审意见"
	path := filepath.Join(library.SkillPath(name), "SKILL.md")
	if !strings.HasPrefix(path, settings.Dir()+string(filepath.Separator)) {
		ui.t.Fatal("skill fixture must be in the disposable profile")
	}
	ui.search("技能", "技能")
	ui.press(ui.find("技能选项"))
	ui.press(ui.find("新建技能"))
	for _, field := range []struct{ label, value string }{{"技能名称", name}, {"说明", description}} {
		ui.call("act", map[string]any{"id": ui.find(field.label), "action": "focus"}, nil)
		ui.input("text", field.value)
	}
	ui.press(ui.find("创建"))
	ui.find("导出技能")
	original, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(original, []byte(description)) {
		ui.t.Fatal("skill was not created in the isolated library", err)
	}
	ui.press(ui.find("取消"))
	ui.press(ui.find("资源操作 " + name))
	ui.press(ui.find("移入回收站"))
	ui.find("取消")
	ui.press(ui.find("移入回收站"))
	waitUntil(ui.t, "skill file did not leave the library", func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err) && ui.element("同步分配") != ""
	})
	// Use two inert packages in the disposable profile to exercise type
	// selection and recovery in the actual window, including the Pi case
	// where a package has skills but no executable extension.
	for _, pkg := range []struct{ kind, id, manifest, metadata string }{
		{"Claude 插件", "review-tools", ".claude-plugin/plugin.json", `{"name":"review-tools","version":"1.0.0"}`},
		{"Pi 包", "notes-kit", "package.json", `{"name":"notes-kit","version":"1.0.0","pi":{"skills":["./skills"]}}`},
	} {
		root := ui.t.TempDir()
		if err := edit.WritePrivate(filepath.Join(root, pkg.manifest), []byte(pkg.metadata)); err != nil {
			ui.t.Fatal(err)
		}
		if err := edit.WritePrivate(filepath.Join(root, "skills", pkg.id, "SKILL.md"), []byte("---\nname: "+pkg.id+"\ndescription: demo\n---\n# Demo")); err != nil {
			ui.t.Fatal(err)
		}
		ui.search(pkg.kind, pkg.kind)
		ui.press(ui.find("安装 " + pkg.kind))
		ui.call("act", map[string]any{"id": ui.find("输入插件包来源"), "action": "focus"}, nil)
		ui.input("text", root)
		ui.press(ui.find("读取插件包"))
		ui.find("取消")
		waitUntil(ui.t, "package preview did not open", func() bool { return ui.element("读取插件包") == "" && ui.element("取消") != "" })
		ui.find("返回上一级")
		ui.press(ui.find("安装 " + pkg.kind))
		ui.press(ui.find("移入回收站 " + pkg.id))
		ui.press(ui.find("移入回收站"))
		waitUntil(ui.t, "package still listed", func() bool { return ui.element("同步分配") != "" && ui.element("移入回收站 "+pkg.id) == "" })
	}
	ui.search("资源回收站", "资源回收站")
	ui.find("彻底删除 " + name)
	ui.find("回收站类型 Claude 插件")
	ui.find("回收站类型 Pi 包")
	ui.snapshot(previews, "background-resource-trash.png")
	ui.press(ui.find("回收站类型 Pi 包"))
	ui.find("查看回收记录 notes-kit")
	if ui.element("查看回收记录 review-tools") != "" || ui.element("清空回收站") != "" {
		ui.t.Fatal("mixed trash categories")
	}
	ui.snapshot(previews, "background-trash-pi.png")
	ui.press(ui.find("全选回收记录"))
	ui.find("恢复所选")
	ui.press(ui.find("永久删除所选"))
	ui.find("永久删除")
	ui.press(ui.find("取消"))
	ui.find("取消选择")
	ui.press(ui.find("回收站类型 技能"))
	ui.find("彻底删除 " + name)
	if ui.element("恢复所选") != "" {
		ui.t.Fatal("selection survived category change")
	}
	ui.press(ui.find("查看回收记录 " + name))
	ui.press(ui.find("恢复"))
	waitUntil(ui.t, "restored skill file changed", func() bool {
		restored, err := os.ReadFile(path)
		return err == nil && bytes.Equal(restored, original) && ui.element("查看回收记录 "+name) == "" && ui.element("返回资源库") != ""
	})
	ui.press(ui.find("回收站类型 全部"))
	ui.find("查看回收记录 review-tools")
	ui.find("查看回收记录 notes-kit")
	ui.press(ui.find("全选回收记录"))
	ui.find("永久删除所选")
	ui.snapshot(previews, "background-trash-selected.png")
	ui.press(ui.find("恢复所选"))
	ui.find("恢复")
	ui.press(ui.find("取消"))
	ui.press(ui.find("取消选择"))
	ui.press(ui.find("返回资源库"))
	ui.find("安装 Pi 包")
	ui.press(ui.find("选择 技能"))
	ui.find("分配 " + name)
	ui.snapshot(previews, "background-resource-restored.png")
}

func (ui *automation) checkAgentVisibility(previews string) {
	t, main := ui.t, ui.window
	t.Helper()
	toggle := func(label string, hidden bool) {
		t.Helper()
		ui.press(ui.find("排序与显示"))
		ui.press(ui.find(label + " Agent codex"))
		if hidden {
			ui.snapshot(previews, "background-agent-order.png")
		}
		ui.press(ui.find("保存"))
		waitUntil(t, "Codex visibility did not persist", func() bool {
			s, err := settings.LoadChecked()
			return err == nil && slices.Contains(s.AgentsHidden, "codex") == hidden
		})
		ui.find("排序与显示")
	}
	toggle("隐藏", true)
	ui.search("切换模型", "切换模型")
	ui.window = ui.hiddenWindows(2)[1].ID
	ui.find("搜索 Agent 或当前模型")
	ui.input("text", "codex")
	waitUntil(t, "hidden Agent still in tray", func() bool {
		nodes := ui.nodes()
		return !slices.ContainsFunc(nodes, func(n uiNode) bool { return n.Label == "切换模型 codex" }) &&
			slices.ContainsFunc(nodes, func(n uiNode) bool {
				return n.Label == "没有匹配的 Agent" || n.Label == "暂无可切换模型的 Agent"
			})
	})
	ui.window = main
	toggle("显示", false)
	ui.find("断开接入")
}

func (ui *automation) checkSubagentRoutes(config, addr, previews string) {
	t := ui.t
	t.Helper()
	set := func(value string) {
		t.Helper()
		ui.press(ui.find("子 Agent 路由模型"))
		ui.press(ui.find("选择子 Agent 路由模型 " + value))
		waitUntil(t, "subagent routing did not persist: "+value, func() bool {
			current, err := settings.LoadChecked()
			return err == nil && current.CodexSubagentModel == value
		})
		ui.find("子 Agent 路由模型")
	}
	set("localtest/other")
	checkCodexRoute(t, config, addr, "collab_spawn", "localtest/demo", "other")
	ui.search("请求路由", "请求路由")
	ui.find("复制目标模型")
	waitUntil(t, "the live inspector did not show the subagent decision", func() bool {
		nodes := ui.nodes()
		return slices.ContainsFunc(nodes, func(n uiNode) bool { return n.Label == "改用 localtest/other" }) &&
			slices.ContainsFunc(nodes, func(n uiNode) bool { return n.Label == "使用子 Agent 指定模型" })
	})
	ui.hiddenWindows(1)
	ui.snapshot(previews, "background-route.png")
	ui.checkRequestPrivacy(previews)
	ui.search("codex", "Codex")
	set(provider.CodexSubagentLead)
	checkCodexRoute(t, config, addr, "", "localtest/demo", "demo")
	checkCodexRoute(t, config, addr, "collab_spawn", "localtest/other", "demo")
	set("")
	checkCodexRoute(t, config, addr, "collab_spawn", "localtest/other", "other")
}

// A completed request must be readable from its route. Turn off request
// content in the temporary profile, then reopen the same route and check
// that its in-memory bodies have actually gone away.
func (ui *automation) checkRequestPrivacy(previews string) {
	ui.t.Helper()
	ui.press(ui.find("请求与响应"))
	ui.press(ui.find("响应"))
	ui.press(ui.find("HTTP 头"))
	ui.press(ui.find("关闭面板"))
	toggle := func(on bool) {
		ui.t.Helper()
		ui.search("显示请求正文", "显示请求正文")
		ui.press(ui.find("显示请求正文"))
		waitUntil(ui.t, "request visibility did not persist", func() bool {
			s, err := settings.LoadChecked()
			return err == nil && s.ShowRequestText == on && s.HideRequestText != on && ui.element("显示请求正文") != ""
		})
	}
	toggle(false)
	ui.search("请求路由", "请求路由")
	ui.press(ui.find("请求与响应"))
	ui.press(ui.find("请求"))
	ui.find("打开隐私设置")
	ui.snapshot(previews, "background-request-hidden.png")
	ui.press(ui.find("关闭面板"))
	toggle(true)
	ui.hiddenWindows(1)
}

func (ui *automation) checkTrayEffort(config string) {
	t := ui.t
	t.Helper()
	ui.press(ui.find("推理强度 codex"))
	ui.find("调整推理强度")
	ui.input("key", "Right")
	waitUntil(t, "effort not applied from the hidden tray", func() bool {
		v, _ := edit.GetTOMLTop(config, "model_reasoning_effort")
		return ui.element("调整推理强度") != "" && v == "high"
	})
	ui.input("key", "Home")
	waitUntil(t, "effort reset lost the model or kept the override", func() bool {
		v, _ := edit.GetTOMLTop(config, "model_reasoning_effort")
		model, _ := edit.GetTOMLTop(config, "model")
		return ui.element("调整推理强度") != "" && v == "" && model == "localtest/other"
	})
	ui.input("key", "Escape")
	ui.find("返回快速面板")
}

func listedModels(t *testing.T, addr, token, userAgent string) []string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", userAgent)
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var models struct{ Data []struct{ ID string } }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&models) != nil {
		return nil
	}
	ids := make([]string, len(models.Data))
	for i, m := range models.Data {
		ids[i] = m.ID
	}
	return ids
}

// The Agent list controls discovery. Existing conversations can still
// name a hidden model, and restoring it must put it back in the tray.
func (ui *automation) checkAgentList(config, addr, previews string) {
	t := ui.t
	t.Helper()
	table, err := edit.GetTOMLTable(config, "model_providers.magpie")
	if err != nil {
		t.Fatal(err)
	}
	listed := func(want ...string) bool {
		ids := listedModels(t, addr, table["experimental_bearer_token"], "codex_cli_rs/0.160.0")
		got := slices.DeleteFunc(ids, func(id string) bool { return !strings.HasPrefix(id, "localtest/") })
		return slices.Equal(got, want)
	}
	if !listed("localtest/demo", "localtest/other") {
		t.Fatal("gateway did not initially list both Codex models")
	}
	// Each change in the Agent's model list is saved immediately. Verify
	// that the live gateway followed each one before making the next.
	ui.press(ui.find("模型列表"))
	ui.press(ui.find("切换列表模型 localtest/other"))
	waitUntil(t, "hidden model still listed", func() bool { return listed("localtest/demo") })
	ui.snapshot(previews, "background-model-list.png")
	checkCodexRoute(t, config, addr, "", "localtest/other", "other")
	ui.press(ui.find("切换列表模型 localtest/other"))
	waitUntil(t, "model did not return to the list", func() bool { return listed("localtest/demo", "localtest/other") })
	if order := ui.element("列表视图 排序"); order != "" {
		ui.press(order)
	} else {
		ui.press(ui.find("列表视图"))
		ui.press(ui.find("选择列表视图 order"))
	}
	ui.press(ui.find("模型移到首位 localtest/other"))
	waitUntil(t, "gateway did not follow the Agent model order", func() bool { return listed("localtest/other", "localtest/demo") })
	ui.hiddenWindows(1)
}

// Use the same endpoint and bearer token that the UI wrote for Codex.
// Each worker starts a new thread: a resumed worker stays on its old model.
func checkCodexRoute(t *testing.T, config, addr, kind, asked, want string) {
	t.Helper()
	table, err := edit.GetTOMLTable(config, "model_providers.magpie")
	if err != nil || table["base_url"] != "http://"+addr+"/v1" || table["wire_api"] != "responses" || table["experimental_bearer_token"] == "" {
		t.Fatalf("Codex does not point at the isolated gateway: %v", err)
	}
	body := fmt.Sprintf(`{"model":%q,"input":"check","stream":false}`, asked)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, table["base_url"]+"/responses", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+table["experimental_bearer_token"])
	req.Header.Set("User-Agent", "codex_cli_rs/0.160.0")
	if kind == "" {
		req.Header.Set("session_id", "lead-1")
	} else {
		req.Header.Set("x-openai-subagent", kind)
		req.Header.Set("x-codex-parent-thread-id", "lead-1")
		req.Header.Set("session_id", fmt.Sprintf("worker-%d", time.Now().UnixNano()))
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || !bytes.Contains(reply, []byte("served "+want)) {
		t.Fatalf("Codex %s expected %s: HTTP %d, %v, %.300s", asked, want, res.StatusCode, err, reply)
	}
	if kind == "collab_spawn" && asked != "localtest/"+want {
		waitUntil(t, "missing Codex subagent decision in the live route", func() bool {
			state, ok := gateway.OwnerTrace(t.Context(), 0, 0)
			for _, r := range state.Routes {
				if r.Done && r.Model == asked && r.Subagent.Moved() && r.Subagent.To == "localtest/"+want {
					return ok && r.Subagent.Asked == asked && r.Status == http.StatusOK
				}
			}
			return false
		})
	}
	if kind == "" {
		kind = "main"
	}
	t.Logf("Codex %s %s reached %s", kind, asked, want)
}

type automation struct {
	t      *testing.T
	conn   net.Conn
	send   *json.Encoder
	recv   *json.Decoder
	window int
}

func (ui *automation) call(method string, params map[string]any, result any) {
	ui.t.Helper()
	if err := ui.request(method, params, result); err != nil {
		ui.t.Fatal(method, err)
	}
}

func (ui *automation) request(method string, params map[string]any, result any) error {
	timeout := 10 * time.Second
	if method == "capture" {
		// Capturing a hidden frame can also create the first WebView2 surface.
		// Allow the plugin's 15-second loading watchdog to report a failure
		// before the socket gives up. Keep the overall test deadline intact.
		timeout += 15 * time.Second
	}
	if err := ui.conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if method != "windows" {
		if params == nil {
			params = map[string]any{}
		}
		params["window"] = ui.window
	}
	if err := ui.send.Encode(map[string]any{"id": 1, "method": method, "params": params}); err != nil {
		return err
	}
	reply := struct {
		Result any
		Error  *struct{ Code, Message string }
	}{Result: result}
	if err := ui.recv.Decode(&reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return fmt.Errorf("%s: %s", reply.Error.Code, reply.Error.Message)
	}
	return nil
}

type windowInfo struct {
	ID               int
	Title, Kind      string
	Visible, Focused bool
}

func (ui *automation) hiddenWindows(count int) []windowInfo {
	t := ui.t
	t.Helper()
	var state struct{ Windows []windowInfo }
	waitUntil(t, "expected hidden MyGo windows", func() bool {
		ui.call("windows", nil, &state)
		for _, w := range state.Windows {
			if w.Kind != "content" || w.Visible || w.Focused {
				t.Fatalf("unexpected window: %+v", w)
			}
		}
		return len(state.Windows) >= count
	})
	if len(state.Windows) != count || state.Windows[0].Title != "Relayouter" {
		t.Fatalf("unexpected windows: %+v", state.Windows)
	}
	return state.Windows
}

type uiNode struct {
	ID, Label, Role string
	States          []string
}

// Windows can defer paint while hidden. Capture builds that frame
// before querying its accessibility tree, including after input.
func (ui *automation) nodes() []uiNode {
	ui.t.Helper()
	ui.call("capture", nil, nil)
	var tree struct{ Nodes []uiNode }
	ui.call("tree", nil, &tree)
	return tree.Nodes
}

func (ui *automation) element(label string) string {
	ui.t.Helper()
	for _, node := range ui.nodes() {
		if node.Label != label || slices.Contains(node.States, "disabled") {
			continue
		}
		switch node.Role {
		case "button", "menuButton", "menuItem", "textField", "switch", "checkBox", "slider":
			return node.ID
		}
	}
	return ""
}

func (ui *automation) find(label string) string {
	ui.t.Helper()
	var id string
	waitUntil(ui.t, "missing enabled element: "+label, func() bool {
		ui.t.Helper()
		id = ui.element(label)
		return id != ""
	})
	return id
}

func (ui *automation) press(id string) {
	ui.t.Helper()
	ui.call("act", map[string]any{"id": id, "action": "press"}, nil)
	ui.call("capture", nil, nil)
}

func (ui *automation) input(kind, value string) {
	ui.t.Helper()
	ui.call("input", map[string]any{"events": []map[string]string{{"type": kind, kind: value}}}, nil)
}

func (ui *automation) checkLanguage(previews string) {
	ui.t.Helper()
	ui.search("主题与字体", "主题与字体")
	ui.press(ui.find("界面语言"))
	ui.press(ui.find("选择界面语言 en"))
	ui.find("Quick find")
	ui.find("Language")
	ui.snapshot(previews, "background-language-en.png")
	ui.press(ui.find("Language"))
	ui.press(ui.find("Select Language 简体中文"))
	ui.find("界面语言")
	ui.find("快速查找")
}

func (ui *automation) search(query, title string) {
	ui.t.Helper()
	ui.find("快速查找")
	ui.input("key", "Ctrl+K")
	ui.find("快速查找输入")
	ui.input("text", query)
	ui.press(ui.find("打开 " + title))
}

func (ui *automation) snapshot(previews, name string) {
	t := ui.t
	t.Helper()
	if previews != "" && !t.Failed() {
		waitUntil(t, "save notice did not clear", func() bool {
			return !slices.ContainsFunc(ui.nodes(), func(n uiNode) bool { return strings.HasPrefix(n.Label, "已更新 Codex") })
		})
	}
	var frame struct {
		PNG           []byte
		Width, Height int
	}
	ui.call("capture", nil, &frame)
	img, err := png.Decode(bytes.NewReader(frame.PNG))
	if err != nil || img.Bounds().Dx() != frame.Width || img.Bounds().Dy() != frame.Height || frame.Width < 320 || frame.Height < 150 {
		t.Fatalf("invalid hidden frame %dx%d: %v", frame.Width, frame.Height, err)
	}
	if previews != "" {
		if err := os.MkdirAll(previews, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(previews, name), frame.PNG, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("captured %s %dx%d", name, frame.Width, frame.Height)
}
