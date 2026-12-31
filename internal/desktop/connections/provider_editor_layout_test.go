package connections

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderOptionsLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	const base = "http://127.0.0.1:4107"
	p := provider.Provider{
		ID: "layout", Name: "本地服务", Chat: base + "/v1", Responses: base + "/v1",
		Anthropic: base, BaseAPI: "responses", Key: "synthetic-key", NoBalanceProbe: true,
		Headers: map[string]string{"X-Auth-Token": "synthetic-header"}, Proxy: "http://localhost:4108",
	}
	if provider.Save(p) != nil {
		t.Fatal("layout fixture failed")
	}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, night := range []bool{false, true} {
			widgets.Theme(night)
			h.sheet = d.providerSheet(nil)
			width := float32(min(size.w, 580))
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Width(width).FillHeight().Background(widgets.Paper).PaddingX(26).Font(widgets.Tokens.Font.En).Children(func() {
					widgets.Row(c, 66).Children(func() { widgets.Label(c, h.sheet.Title, 24, widgets.Ink).FontWeight(700) })
					widgets.Rule(c)
					widgets.ScrollPage(c, "form", func() {
						ui.Box(c).Height(20)
						h.sheet.Body(c)
					})
					widgets.Rule(c)
					widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
						widgets.Button(c, "取消", false, func() {})
						widgets.Button(c, widgets.Fallback(h.sheet.Submit, "保存"), true, func() {})
					})
				})
			}, size.w, size.h)
			tt.SetScale(size.scale)
			tt.SetDark(night)
			check := func(page string, labels ...string) {
				t.Helper()
				tt.Frame()
				for _, label := range labels {
					rect, ok := tt.Find(label)
					if !ok || rect.X < 25 || rect.X+rect.W > width-25 || rect.W < 20 || rect.Y < 66 || rect.Y+rect.H > float32(size.h)-66 {
						t.Fatalf("%dx%d scale %v, dark %t: clipped %s %v", size.w, size.h, size.scale, night, label, rect)
					}
				}
				if tt.HasText(p.Key) || tt.HasText(p.Headers["X-Auth-Token"]) || tt.HasText(p.Proxy) {
					t.Fatal("sensitive setup data in layout")
				}
				if folder := os.Getenv("RELAYOUTER_PREVIEWS"); folder != "" {
					name := fmt.Sprintf("editor-%s-%d-%t.png", page, size.w, night)
					f, err := os.Create(filepath.Join(folder, name))
					if err != nil {
						t.Fatal("opening synthetic preview failed")
					}
					err = png.Encode(f, tt.Image())
					if f.Close() != nil || err != nil {
						t.Fatal("writing synthetic preview failed")
					}
				}
			}
			check("add", "基础设置", "代理与兼容", "快捷填写", "主协议 System One", "OpenAI Chat", "输入 API Key")
			editorClick(t, tt, "快捷填写")
			changeModelField(t, tt, "快捷填写内容", base+"/v1/responses "+p.Key)
			editorClick(t, tt, "填入表单")
			check("filled", "OpenAI Responses", "撤销地址填写", "输入 API Key")
			editorClick(t, tt, "撤销地址填写")
			tt.Scroll(180, 170, 0, 400)
			editorClick(t, tt, "协议探测")
			tt.Scroll(180, 170, 0, 400)
			check("detect", "探测模型", "开始探测", "逐个探测")
			tt.Scroll(180, 170, 0, -1000)
			d.editAddresses(p.ID)
			check("edit", "主协议 Responses", "OpenAI Responses")
			editorClick(t, tt, "更多地址")
			check("address", "从主地址补齐", "OpenAI Chat", "Anthropic Messages")
			if r, ok := tt.Find("输入OpenAI Chat"); !ok || r.W < 320 {
				t.Fatalf("secondary endpoint too narrow to review: %+v", r)
			}
			editorClick(t, tt, "请求与认证")
			check("request", "Anthropic 认证头 Authorization: Bearer", "更换额外请求头 1", "移除额外请求头 1")
			editorClick(t, tt, "代理与兼容")
			check("proxy", "更换代理地址", "上游传输 仅非流式", "Responses WebSocket 关闭")
			editorClick(t, tt, "基础设置")
			tt.Scroll(180, 170, 0, 400)
			editorClick(t, tt, "不脱敏发送")
			tt.Scroll(180, 170, 0, 400)
			tt.Advance(180 * time.Millisecond)
			check("masking", "协议探测", "不脱敏发送", "开关 不脱敏发送", "删除供应商")
			tt.Scroll(180, 170, 0, -1000)
			subscription := newProviderEditor(&provider.Provider{
				Name: "ChatGPT", ID: "codex", Account: &provider.Account{Agent: "codex"},
				Responses: base + "/v1", Proxy: p.Proxy,
			})
			h.sheet = &core.Sheet{Title: "编辑供应商", Body: subscription.subscriptionFields}
			check("subscription", "显示名称", "更换代理地址", "Responses WebSocket 关闭", "开关 使用 Responses 原生上下文压缩")
			remote, _ := provider.FromPreset(provider.RemoteMagpiePreset)
			remote.Chat = base + "/v1"
			remote.Addresses = []string{"http://127.0.0.1:4321", "http://user:" + p.Key + "@127.0.0.1:4322"}
			v := newProviderEditor(&remote)
			v.tab = "api"
			h.sheet = &core.Sheet{Title: "编辑供应商", Body: func(c *ui.Context) {
				v.tabs(c)
				v.moreAddresses(c, h.sheet)
			}}
			check("remote", "更多地址", "添加备用地址", "更换备用地址 1", "移除备用地址 2")
			local, _ := provider.FromPreset(provider.OMLXPreset)
			v = newProviderEditor(&local)
			v.adding = true
			h.sheet = &core.Sheet{Title: "添加供应商", Body: func(c *ui.Context) {
				v.tabs(c)
				v.basicFields(c, h.sheet)
			}}
			check("local", "输入服务器地址", "输入 API Key")
			decision, _ := provider.FromPreset("bailian-decision")
			decision.Decide = "https://ws-sample.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1"
			v = newProviderEditor(&decision)
			h.sheet = &core.Sheet{Title: "编辑供应商", Body: func(c *ui.Context) {
				v.tabs(c)
				v.basicFields(c, h.sheet)
				d.keysLink(c, v.keysURL())
			}}
			check("workspace", "地区与套餐", "输入工作空间 ID")
			if tt.HasText("ws-sample") || !tt.HasText("Singapore") || !tt.HasText("创建 API Key") {
				t.Fatal("workspace field, region or keys link failed")
			}
		}
	}
}
