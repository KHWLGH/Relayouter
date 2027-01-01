package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestSheetValidationAndFeedback(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Ctx = t.Context()
	value := ""
	submits := 0
	s := &core.Sheet{Title: "连接设置", Saved: "已更新连接设置", Transient: true,
		Dirty: func() bool { return value != "" },
		Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "Gateway", "本机网关", "本机测试连接", "已启用")
			widgets.FormSection(c, "连接", "为当前连接设置易于区分的名称。")
			widgets.Input(c, "名称", "请输入名称", &value)
		},
		Validate: func() string {
			if value == "" {
				return "请先填写连接名称"
			}
			return ""
		},
		Submit: "应用", SubmitLocal: func() { submits++ },
	}
	d.PromptSheet(s)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		d.overlays(c, 420)
	}, 560, 420)
	tt.Frame()
	if !tt.HasText("请先填写连接名称") {
		t.Fatal("validation missing", tt.Texts())
	}
	saveUIPreview(t, tt, "feedback-invalid")
	_ = tt.Click("应用")
	if submits != 0 {
		t.Fatal("invalid draft applied")
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, "名称")
	if !ok {
		t.Fatal("missing input")
	}
	tt.ClickAt(field.Bounds.X+12, field.Bounds.Y+12)
	tt.Type("测试")
	tt.Frame()
	if tt.HasText("请先填写连接名称") || !tt.HasText("未保存") {
		t.Fatal("form did not recover", tt.Texts())
	}
	if err := tt.Click("应用"); err != nil || submits != 1 {
		t.Fatal("valid draft not submitted", err)
	}
	s.Submit, s.SubmitLocal = "", nil
	s.Apply = func(context.Context) (string, error) { return "", nil }
	d.finishSheet(s, "", errors.New(strings.Repeat("连接已变化，请检查本机服务。", 24)))
	tt.Frame()
	if d.Dialog != s || value != "测试" || s.Issue == "" {
		t.Fatal("failed write lost draft")
	}
	for _, label := range []string{"保存", "取消", "关闭提示"} {
		if b, ok := tt.Find(label); !ok || b.Y < 0 || b.Y+b.H > 420 {
			t.Fatalf("clipped %s: %v", label, b)
		}
	}
	saveUIPreview(t, tt, "feedback-failure")
	if err := tt.Click("关闭提示"); err != nil || s.Issue != "" || d.Dialog != s {
		t.Fatal(err, "dismissed the editor")
	}
	s.Working = true
	s.Validate = func() string { t.Fatal("validation while writing"); return "" }
	s.Dirty = func() bool { t.Fatal("reading draft while writing"); return false }
	tt.Frame()
	if !tt.HasText("正在保存") {
		t.Fatal("missing progress")
	}
	d.finishSheet(s, "", nil)
	tt.Frame()
	if d.Dialog != nil || !tt.HasText(s.Saved) || d.NoticeIcon != "ok" {
		t.Fatal("wrong success message", tt.Texts())
	}
}

func TestInlineFeedback(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Saving = true
	d.WriteStarted = time.Now().Add(-time.Second)
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(widgets.WindowTheme); d.renderNotice(c) }, 560, 420)
	if !tt.HasText("正在处理") {
		t.Fatal("missing progress")
	}
	d.Saving = false
	d.ReportError(errors.New("更新失败，请检查代理地址后重试"))
	tt.Frame()
	if d.NoticeIcon != "alert" || time.Until(d.Expires) < 5*time.Second {
		t.Fatal("error too short")
	}
	saveUIPreview(t, tt, "feedback-inline")
	if err := tt.Click("关闭错误提示"); err != nil || !d.Expires.IsZero() {
		t.Fatal("error not dismissed", err)
	}
	d.Tell("已刷新")
	tt.Frame()
	if d.NoticeIcon != "" || !tt.HasText("已刷新") {
		t.Fatal("stale error state")
	}
}
