package desktop

import (
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestUsageLocales(t *testing.T) {
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	d := fixture()
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, lang := range []string{"en", "de", "ko", "ja", "zh-TW", "zh"} {
		i18n.Set(lang)
		tt.SetLocale(lang)
		for _, item := range []struct{ section, tab, sub, name string }{
			{"01-Usage", "概览", "", "overview"},
			{"01-Usage", "额度", "", "quota"},
			{"02-Requests", "", "", "requests"},
			{"01-Usage", "上下文", "", "context"},
			{"01-Usage", "会话", "", "activity"},
			{"02-Requests", "", "请求路由", "trace"},
			{"02-Requests", "", "脱敏记录", "masks"},
		} {
			d.Section, d.Tab, d.Sub = item.section, item.tab, item.sub
			tt.Frame()
			saveUIPreview(t, tt, "usage-"+item.name+"-"+lang)
			for _, v := range tt.Texts() {
				if strings.Contains(v, " · ") || strings.Contains(v, "%!") {
					t.Errorf("%s %s: unexpected formatting in %q", lang, item.name, v)
				}
				if lang != "en" && lang != "de" && lang != "ko" {
					continue
				}
				// Fixture session titles and tags are user content in every locale.
				if item.name == "context" || item.name == "activity" {
					switch v {
					case "用量页首次打开优化", "修复窗口缩放与字体渲染", "整理供应商路由规则", "历史会话全文搜索", "对齐额度卡片与周期计算", "本机缓存读取性能测试":
						continue
					}
					if strings.HasSuffix(v, "桌面端") {
						continue
					}
				}
				if strings.ContainsFunc(v, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					t.Errorf("%s %s: untranslated %q", lang, item.name, v)
				}
			}
			var actions []string
			switch item.name {
			case "requests":
				actions = []string{"请求趋势", "请求热力图", "筛选", "导出 CSV"}
			case "trace":
				actions = []string{"暂停更新"}
			case "context":
				actions = []string{"搜索上下文会话", "定位 Agent 画像"}
			}
			var edge float32
			for _, action := range actions {
				rect, ok := tt.Find(i18n.T(action))
				if !ok || rect.W < 12 || rect.H < 12 || rect.X < edge || rect.X+rect.W > minWidth || rect.Y+rect.H > minHeight {
					t.Errorf("%s %s: missing, overlapping or clipped %q at %v", lang, item.name, action, rect)
				}
				edge = rect.X + rect.W
			}
		}
	}
}
