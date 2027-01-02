package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func detectServer(t *testing.T, handle http.HandlerFunc) string {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	srv := httptest.NewServer(handle)
	t.Cleanup(srv.Close)
	original := http.DefaultTransport
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != srv.Listener.Addr().String() {
			t.Error("unexpected probe destination")
			return nil, errors.New("outside the test server")
		}
		return new(net.Dialer).DialContext(ctx, network, addr)
	}}
	http.DefaultTransport = transport
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		http.DefaultTransport = original
	})
	return srv.URL
}

const detectChatReply = `{"id":"fixture","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}]}`

func TestProviderDetectWholeEndpoints(t *testing.T) {
	var calls atomic.Int32
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.RawQuery != "" {
			t.Error("unexpected lookup or query")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			fmt.Fprint(w, detectChatReply)
		case "/openai/v1/responses":
			if r.Header.Get("Authorization") != "Bearer synthetic-first" {
				t.Error("missing OpenAI authorization")
			}
			fmt.Fprint(w, `{"object":"response","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hi"}]}]}`)
		case "/relay/v1/messages":
			if r.Header.Get("Anthropic-Version") == "" || r.Header.Get("X-Api-Key") != "synthetic-first" {
				t.Error("missing Anthropic headers")
			}
			fmt.Fprint(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"hi"}]}`)
		case "/v1beta/models/gemini-fixture:generateContent":
			if r.Header.Get("X-Goog-Api-Key") != "synthetic-first" {
				t.Error("missing Gemini authorization")
			}
			fmt.Fprint(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}]}`)
		default:
			t.Errorf("unexpected request path %s", r.URL.Path)
			http.Error(w, "fixture", http.StatusBadRequest)
		}
	})
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.key, v.baseAPI = true, "synthetic-first", "gemini"
	v.field("gemini").text = base + "/v1beta/models/old:generateContent"
	v.field("responses").text = base + "/openai/v1/responses"
	v.field("anthropic").text = base + "/relay/v1/messages"
	// The one Gemini model is outside the batch limit. Automatic detection
	// still issues just one request per API.
	var ids []string
	for i := range provider.DetectMax {
		ids = append(ids, fmt.Sprintf("sample-%d", i))
	}
	ids = append(ids, "gemini-fixture")
	stageProviderModels(t, v, ids...)
	draft := v.detectDraft()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := draft.detect(ctx, "", false); !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatal("canceled detection should not contact the server")
	}
	report, err := draft.detect(t.Context(), "", false)
	if err != nil || len(report.apis) != 4 || calls.Load() != 4 || report.note != "" ||
		slices.ContainsFunc(report.apis, func(r detectedAPI) bool { return !r.ok }) {
		t.Fatalf("unexpected protocol results %v %v", report, err)
	}
	if err := v.adoptDetected(draft, report.apis); err != nil || v.baseAPI != "gemini" ||
		v.field("chat").text != base+"/v1" || v.field("responses").text != base+"/openai/v1" ||
		v.field("anthropic").text != base+"/relay" || v.field("gemini").text != base+"/v1beta" {
		t.Fatal("adoption did not retain the four normalized bases", err)
	}
}

func TestProviderDetectDeadlineStatus(t *testing.T) {
	var result provider.Detection
	result.Base, result.Model = "https://example.invalid/v1", "fixture"
	result.Error = "not asked: out of time"
	if detectStatus(result) != "未发出" {
		t.Fatal("queued model counted as a failed request")
	}
	result.Status, result.Error = 200, "no answer in 12s"
	if detectStatus(result) != "超时" {
		t.Fatal("stream timed out after HTTP headers arrived")
	}
	result.Status, result.Error = 403, "upstream context deadline exceeded"
	if detectStatus(result) != "失败 403" {
		t.Fatal("vendor message masked the actual HTTP status")
	}
}

func TestProviderDetectStreamOnly(t *testing.T) {
	var streamed atomic.Int32
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			http.Error(w, "unsupported", http.StatusForbidden)
			return
		}
		var req struct {
			Model  string
			Stream bool
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request body")
			return
		}
		if !req.Stream {
			t.Error("expected a streaming Responses probe")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Stream must be set to true"}}`)
			return
		}
		streamed.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"type":"response.created"}`)
		fmt.Fprintln(w)
		if req.Model == "broken" {
			fmt.Fprintln(w, `data: {"type":"response.failed","response":{"error":{"message":"private-fixture-error"}}}`)
		} else {
			fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"hello"}`)
		}
		fmt.Fprintln(w)
	})
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.key, v.field("chat").text = true, "fixture-stream-key", base
	report, err := v.detectDraft().detect(t.Context(), "broken,working", true)
	if err != nil || streamed.Load() != 2 || len(report.models) != 2 || len(report.apis) != 4 {
		t.Fatal("expected one streaming probe per model", streamed.Load(), err)
	}
	if report.models[0].status[1] != "响应无效" || report.models[1].status[1] != "通过" ||
		!report.apis[1].selected || report.apis[1].model != "working" || strings.Contains(fmt.Sprint(report), "private-fixture-error") {
		t.Fatal("a failed SSE event was confused with an HTTP success")
	}
}

func TestProviderDetectSaved(t *testing.T) {
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture") != "synthetic-header" || r.URL.RawQuery != "" ||
			!strings.Contains(r.Header.Get("Authorization")+r.Header.Get("X-Api-Key")+r.Header.Get("X-Goog-Api-Key"), "synthetic-key") {
			t.Error("incorrect saved request settings")
		}
		switch {
		case r.URL.Path == "/relay/chat/completions":
			http.NotFound(w, r)
		case r.URL.Path == "/relay/v1/chat/completions":
			fmt.Fprint(w, detectChatReply)
		case r.URL.Path == "/relay/v1/messages":
			fmt.Fprint(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"hi"}]}`)
		case strings.HasPrefix(r.URL.Path, "/different/models/"):
			http.Error(w, "private-reply", http.StatusForbidden)
		default:
			t.Error("unexpected endpoint, private URL or list request")
			http.NotFound(w, r)
		}
	})
	p := provider.Provider{
		ID: "probe", Name: "Fixture", Chat: base + "/relay", Responses: base + "/hidden?private=yes",
		Gemini: base + "/different", Key: "synthetic-key", Headers: map[string]string{"X-Fixture": "synthetic-header"},
		Models: []string{"gpt-fixture"}, NoBalanceProbe: true,
	}
	if provider.Save(p) != nil {
		t.Fatal("fixture failed")
	}
	before := savedProviderOptions(t, p.ID)
	v := newProviderEditor(before)
	draft := v.detectDraft()
	report, err := draft.detect(t.Context(), "", true)
	if err != nil || len(report.apis) != 4 || len(report.models) != 1 ||
		report.apis[0].base != base+"/relay/v1" || !report.apis[0].ok || report.apis[1].status != "已跳过" ||
		!report.apis[2].ok || report.apis[3].ok || report.apis[3].status != "失败 403" {
		t.Fatal("saved model, private URL, partial failure or /v1 retry mishandled")
	}
	for _, text := range []string{"private", "hidden", "synthetic"} {
		if strings.Contains(fmt.Sprint(report), text) {
			t.Fatal("sensitive value retained in results")
		}
	}
	report.apis[3].selected = true
	if v.adoptDetected(draft, report.apis) != nil || v.field("chat").text != base+"/relay/v1" ||
		v.field("anthropic").text != base+"/relay" || v.field("responses").text != "" ||
		v.field("gemini").text != p.Gemini || !reflect.DeepEqual(before, savedProviderOptions(t, p.ID)) {
		t.Fatal("probe or adoption changed persistent settings or an unselected endpoint")
	}
	if v.save() != nil {
		t.Fatal("could not confirm the staged settings")
	}
	live := savedProviderOptions(t, p.ID)
	if live.Chat != base+"/relay/v1" || live.Responses != before.Responses || live.Anthropic != base+"/relay" ||
		live.Gemini != before.Gemini || live.Key != before.Key || !reflect.DeepEqual(live.Headers, before.Headers) {
		t.Fatal("confirmation lost private values or selected URLs")
	}
}

func TestProviderDetectTypedAndDecision(t *testing.T) {
	var lists, decisions atomic.Int32
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization")+r.Header.Get("X-Api-Key")+r.Header.Get("X-Goog-Api-Key"), "synthetic-first") {
			t.Error("probe must use the first typed key")
		}
		switch r.URL.Path {
		case "/catalog":
			lists.Add(1)
			fmt.Fprint(w, `{"data":[{"id":"auto-model"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, detectChatReply)
		case "/v1/systemone":
			decisions.Add(1)
			fmt.Fprint(w, `{"answers":{"ok":true}}`)
		default:
			http.Error(w, "private-reply", http.StatusBadRequest)
		}
	})
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.key = true, "synthetic-first, synthetic-second"
	v.field("chat").text = base + "/v1/chat/completions"
	v.field("models").text = base + "/catalog"
	report, err := v.detectDraft().detect(t.Context(), "", false)
	if err != nil || len(report.apis) != 4 || !report.apis[0].ok || report.apis[0].model != "auto-model" || lists.Load() != 1 {
		t.Fatal("auto model list was not used")
	}
	v.listOff = true
	if _, err := v.detectDraft().detect(t.Context(), "", false); err == nil || lists.Load() != 1 {
		t.Fatal("disabled list was fetched")
	}
	report, err = v.detectDraft().detect(t.Context(), "typed-model", false)
	if err != nil || !report.apis[0].ok || report.apis[0].model != "typed-model" || lists.Load() != 1 {
		t.Fatal("single typed model not used")
	}
	v.baseAPI, v.field("decide").text = "decide", base+"/v1/systemone"
	if _, err := v.detectDraft().detect(t.Context(), "one,two", true); err == nil || decisions.Load() != 0 {
		t.Fatal("decision API received a batch probe")
	}
	report, err = v.detectDraft().detect(t.Context(), "single", false)
	if err != nil || len(report.apis) != 1 || !report.apis[0].ok || report.apis[0].api != "decide" ||
		report.apis[0].base != base+"/v1" || decisions.Load() != 1 || len(provider.All()) != 0 {
		t.Fatal("decision detection did not stay an isolated draft")
	}
}

func TestProviderDetectGuards(t *testing.T) {
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("wrong origin") }))
	defer other.Close()
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	p := provider.Provider{ID: "guard", Name: "Guard", Chat: base + "/v1", Key: "synthetic-key", Headers: map[string]string{"X-Test": "synthetic-header"}}
	if provider.Save(p) != nil {
		t.Fatal("fixture failed")
	}
	v := newProviderEditor(savedProviderOptions(t, p.ID))
	for _, api := range []string{"chat", "responses", "anthropic", "gemini", "models", "decide"} {
		v.field(api).text = other.URL
		if api == "decide" {
			v.baseAPI = api
		}
		if _, err := v.detectDraft().detect(t.Context(), "", false); err == nil || calls.Load() != 0 {
			t.Fatalf("cross-origin %s URL accepted", api)
		}
		v.field(api).text = v.field(api).initial
	}
	v.baseAPI = "chat"
	for _, raw := range []string{base + "/" + p.Key, base + "?private", base + "/%73ynthetic-key"} {
		v.field("chat").text = raw
		if _, err := v.detectDraft().detect(t.Context(), "model", false); err == nil || strings.Contains(err.Error(), p.Key) || calls.Load() != 0 {
			t.Fatal("private draft address accepted or exposed")
		}
	}
	v.field("chat").text = p.Chat
	draft := v.detectDraft()
	if _, err := draft.detect(t.Context(), p.Key, false); err == nil || calls.Load() != 0 {
		t.Fatal("key copied as model")
	}
	report, err := draft.detect(t.Context(), "model", false)
	if err != nil || len(report.apis) != 4 || report.apis[0].ok || calls.Load() == 0 {
		t.Fatal("redirect accepted or probe skipped")
	}
	v.options.headers[0].remove = true
	if v.matchesDetect(draft) || draft.options.headers[0].remove {
		t.Fatal("mutable request header shared with worker")
	}
	p.Key = "synthetic-replacement"
	if provider.Save(p) != nil {
		t.Fatal("fixture change failed")
	}
	calls.Store(0)
	if _, err := draft.detect(t.Context(), "model", false); !errors.Is(err, core.ErrChanged) || calls.Load() != 0 {
		t.Fatal("stale provider contacted")
	}
}

func TestProviderDetectHoverInset(t *testing.T) {
	widgets.LoadDesign()
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	v := newProviderEditor(&provider.Provider{Key: "synthetic-key"})
	form := &core.Sheet{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).PaddingX(14).Children(func() { d.providerDetect(c, form, v) })
	}, 552, 64)
	tt.Frame()
	editorClick(t, tt, "协议探测")
	tt.Frame()
	right, ok := tt.Find("收起")
	// Text ends on the form edge. The highlight extends into the outer
	// padding, leaving the same ten DIP of breathing room on both sides.
	if !ok || right.X+right.W != 552-14 {
		t.Fatalf("right edge %v", right)
	}
	y := right.Y + right.H/2
	tt.Move(270, y)
	tt.Frame()
	frame := tt.Image()
	for _, x := range []int{9, 543} {
		if frame.At(x, int(y)) == frame.At(2, int(y)) {
			t.Fatal("missing hover margin", x)
		}
	}
	if folder := os.Getenv("RELAYOUTER_PREVIEWS"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(folder, "protocol-hover.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, frame); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderDetectPanel(t *testing.T) {
	var calls atomic.Int32
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch {
		case r.URL.Path == "/v1/chat/completions" && in.Model == "first":
			fmt.Fprint(w, detectChatReply)
		case r.URL.Path == "/v1/responses" && in.Model == "second":
			fmt.Fprint(w, `{"object":"response","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hi"}]}]}`)
		default:
			http.Error(w, "private-reply", http.StatusBadRequest)
		}
	})
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	check := newProviderEditor(&provider.Provider{})
	check.adding, check.field("chat").text = true, base
	stageProviderModels(t, check, "first", "second", "first")
	report, err := check.detectDraft().detect(t.Context(), "", true)
	if err != nil || len(report.models) != 2 ||
		report.models[0].status[0] != "通过" || report.models[0].status[1] != "失败 400" ||
		report.models[1].status[0] != "失败 400" || report.models[1].status[1] != "通过" {
		t.Fatal("individual model results lost or replaced with protocol totals")
	}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, dark := range []bool{false, true} {
			widgets.Theme(dark)
			v := newProviderEditor(&provider.Provider{})
			v.adding, v.key = true, "synthetic-key"
			stageProviderModels(t, v, "first", "second", "first")
			v.field("chat").text = base
			form := &core.Sheet{}
			width := min(float32(size.w), 580)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Width(width).FillHeight().PaddingX(26).Background(widgets.Paper).Children(func() {
					widgets.ScrollPage(c, "form", func() { d.providerDetect(c, form, v) })
				})
			}, size.w, size.h)
			tt.SetScale(size.scale)
			tt.SetDark(dark)
			before := calls.Load()
			editorClick(t, tt, "协议探测")
			if calls.Load() != before || tt.HasText("采用所选地址") {
				t.Fatal("opening ran a probe")
			}
			editorClick(t, tt, "逐个探测")
			for until := time.Now().Add(5 * time.Second); !tt.HasText("采用所选地址") && time.Now().Before(until); {
				time.Sleep(5 * time.Millisecond)
				tt.Frame()
			}
			for _, label := range []string{"探测模型", "开始探测", "逐个探测", "采用 Chat", "采用 Gemini", "first", "second", "采用所选地址"} {
				rect, ok := tt.Find(label)
				if !ok || rect.X < 25 || rect.X+rect.W > width-25 || rect.W < 12 || rect.Y < 0 || rect.Y+rect.H > float32(size.h) {
					t.Fatalf("clipped %s at %dx%d, dark %t: %v", label, size.w, size.h, dark, rect)
				}
			}
			if !tt.HasText("2 个协议通过") || tt.HasText("private-reply") || tt.HasText(v.key) || v.field("responses").text != "" {
				t.Fatal("incorrect, unsafe or automatically applied report")
			}
			editorClick(t, tt, "采用 Chat")
			editorClick(t, tt, "采用所选地址")
			if v.field("chat").text != base || v.baseAPI != "responses" || v.field("responses").text != base+"/v1" || !tt.HasText("保存后生效") {
				t.Fatal("adoption did not honor individual selections")
			}
			v.fill.undo()
			if v.baseAPI != "chat" || v.field("responses").text != "" {
				t.Fatal("undo failed")
			}
		}
	}
}

func TestProviderDetectCancellation(t *testing.T) {
	started, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			stopped <- struct{}{}
		case <-time.After(4 * time.Second):
			t.Error("request outlived its panel")
		}
	})
	wait := func(c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(3 * time.Second):
			t.Fatal("expected one request and prompt cancellation")
		}
	}
	widgets.LoadDesign()
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	for _, action := range []string{"取消探测", "协议探测", "改址", "预设", "关闭"} {
		v := newProviderEditor(&provider.Provider{})
		v.adding, v.baseAPI, v.field("decide").text = true, "decide", base+"/v1"
		form := &core.Sheet{}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			if form != nil {
				d.providerDetect(c, form, v)
			}
		}, 560, 420)
		editorClick(t, tt, "协议探测")
		editorClick(t, tt, "探测模型")
		tt.Type("fixture")
		editorClick(t, tt, "开始探测")
		wait(started)
		switch action {
		case "改址":
			v.field("decide").text = base + "/other"
		case "预设":
			preset, _ := provider.FromPreset("ollama")
			v = newProviderEditor(&preset)
		case "关闭":
			form = nil
		default:
			editorClick(t, tt, action)
		}
		tt.Frame()
		wait(stopped)
		tt.Frame()
		if tt.HasText("采用所选地址") || tt.HasText("取消探测") || action == "预设" && tt.HasText("协议探测") {
			t.Fatalf("stale result after %s", action)
		}
	}
}

func TestProviderDetectChangedDuringRequest(t *testing.T) {
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		p, err := provider.Find("changing")
		if err != nil {
			t.Error("fixture missing")
			return
		}
		p.Key = "synthetic-new"
		if provider.Save(*p) != nil {
			t.Error("concurrent change failed")
		}
		fmt.Fprint(w, `{"answers":{"ok":true}}`)
	})
	p := provider.Provider{ID: "changing", Name: "Fixture", Decide: base + "/v1", Key: "synthetic-old"}
	if provider.Save(p) != nil {
		t.Fatal("fixture failed")
	}
	v := newProviderEditor(savedProviderOptions(t, p.ID))
	draft := v.detectDraft()
	report, err := draft.detect(t.Context(), "fixture", false)
	if !errors.Is(err, core.ErrChanged) || len(report.apis) != 0 {
		t.Fatal("in-flight provider change published a stale result")
	}
	// A result can also be waiting in the channel before the next frame.
	done := make(chan detectReport, 1)
	done <- detectReport{apis: []detectedAPI{{api: "decide", base: p.Decide, selected: true, ok: true}}}
	panel := providerDetectPanel{open: true, draft: draft, done: done}
	v.field("decide").text = base + "/other"
	panel.poll(v)
	if panel.draft != nil || panel.done != nil || len(panel.report.apis) != 0 ||
		!errors.Is(v.adoptDetected(draft, (<-done).apis), core.ErrChanged) || v.field("decide").text != base+"/other" {
		t.Fatal("queued results overwrote a newer edit")
	}
}
