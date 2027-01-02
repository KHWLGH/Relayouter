package connections

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestGatewayModelMediaAndCopy(t *testing.T) {
	detect, _ := globalAgentFixture(t)
	p := provider.Provider{ID: "studio", Name: "Studio", Chat: "http://127.0.0.1:1/v1", Key: "sample",
		NoBalanceProbe: true, Models: []string{"chat"}, Decisions: "http://127.0.0.1:1/v1",
		DecisionIDs: []string{"chat"}, HiddenDrawers: []string{"private"}, HiddenAPIModels: []string{"hidden-speech"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	items := []catalog.Model{
		{ID: "chat"}, {ID: "private", Draws: true}, {ID: "clip", Films: true}, {ID: "blocked", Films: true},
		{ID: "embed", Serves: catalog.ServesEmbedding}, {ID: "rank", Serves: catalog.ServesRerank},
		{ID: "dictate", Serves: catalog.ServesTranscription}, {ID: "speak", Serves: catalog.ServesSpeech},
		{ID: "hidden-speech", Serves: catalog.ServesSpeech},
	}
	for i := range 7 {
		items = append(items, catalog.Model{ID: fmt.Sprintf("image-%d", i), Draws: true})
	}
	if err := catalog.SaveLive(p.ID, p.Chat, items); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetDisabledModels([]string{"studio/blocked"}); err != nil {
		t.Fatal(err)
	}
	l, err := readGlobalAgentModels(t.Context(), detect)
	if err != nil {
		t.Fatal(err)
	}
	ids := strings.Join(l.copyIDs, "\n")
	if len(l.kinds) != len(mediaKinds)+2 || strings.Count(ids, "studio/chat") != 1 || l.total != len(l.copyIDs) || len(l.models) <= l.total {
		t.Fatalf("expected all kinds with distinct chat/decision IDs: %+v, %s", l.kinds, ids)
	}
	for _, id := range []string{"studio/blocked", "studio/private", "studio/hidden-speech"} {
		if slices.Contains(l.copyIDs, id) {
			t.Fatalf("copy exposed unavailable ID %q", id)
		}
	}
	if !l.folded["media:"+provider.KindImage] || !slices.Contains(l.copyIDs, "studio/image-6") {
		t.Fatal("copies must include rows under a collapsed section")
	}
	l.query = "Studio"
	l.filter()
	batch := l.batch(l.filtered, false, false)
	if len(batch.selected) != 1 || !batch.selected["studio/chat"] {
		t.Fatal("media rows received a global switch", batch.selected)
	}
	for _, width := range []int{312, 812} {
		l.kind, l.query = provider.KindImage, ""
		l.filter()
		if len(l.copyIDs) != 7 || len(l.display) != 8 || !strings.HasPrefix(l.copyIDs[0], "studio/image-") {
			t.Fatal("kind did not expand and copy its own rows", l.copyIDs)
		}
		d := &Manager{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: float32(width)}, Host: &agentPageHost{}}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Background(widgets.Paper).Children(func() { gatewayModelView{l, d, detect, false}.view(c) })
		}, width, 490)
		tt.Frame()
		for _, key := range []string{"网关模型类型", "复制匹配的模型 ID", "复制接口路径 " + gateway.MediaPaths[provider.KindImage], "复制网关模型 ID studio/image-6"} {
			r, ok := tt.Find(key)
			if !ok || r.X < 0 || r.X+r.W > float32(width) || r.W < 20 {
				t.Fatalf("missing or clipped %s at %d: %v, %v", key, width, r, tt.Texts())
			}
		}
		if _, found := tt.Find("切换全局模型 studio/image-6"); found {
			t.Fatal("media row exposed an agent visibility switch")
		}
		saveRoutePreview(t, fmt.Sprintf("gateway-media-%d", width), tt)
		l.kind, l.query = "", "studio"
		l.filter()
		tt.SetSize(width, 1080)
		tt.Frame()
		saveRoutePreview(t, fmt.Sprintf("gateway-kinds-%d", width), tt)
	}
	l.query = "studio 语音转文字"
	l.filter()
	if !slices.Equal(l.copyIDs, []string{"studio/dictate"}) {
		t.Fatal("media search or ID copying included other kinds", l.copyIDs)
	}
}
