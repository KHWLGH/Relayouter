package inspector

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type maskLogHost struct {
	Host
	sheet *core.Sheet
}

func (h *maskLogHost) PromptSheet(s *core.Sheet) { h.sheet = s }

func TestMaskHistoricalRouteAndClear(t *testing.T) {
	testenv.IsolateMagpie(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	widgets.LoadDesign()
	now := time.Now()
	file := filepath.Join(maskrec.Dir(), now.Format(time.DateOnly)+".jsonl")
	if err := os.MkdirAll(maskrec.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"key":%d,"route":712584,"model":"previous","values":[{"a":"unread","k":"IMAGE","n":1}]}`, now.UnixNano())
	if err := os.WriteFile(file, []byte(body+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	log, more := maskRecords(t.Context(), core.MaskTarget{Route: 712584}, 1, maskrec.Filter{Blocked: true}, "unrelated")
	if more || len(log) != 1 || !maskMatches(log[0], "图片未识别") || maskNote(log[0]) != "图片未识别" {
		t.Fatal("saved trace without a record ID did not resolve", log)
	}
	h := &maskLogHost{}
	d := Inspector{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 536}, Host: h}
	d.maskMenu.Search, d.maskBefore, d.maskFilter.Blocked = "query", []int64{1}, true
	d.Masks.Data = &MaskView{}
	tt := ui.NewTester(func(c *ui.Context) { d.MaskSummary(c, maskrec.Summary{}, 485) }, 536, 50)
	if err := tt.Click("清空脱敏记录"); err != nil || h.sheet == nil || h.sheet.Submit != "清空" {
		t.Fatal("clear did not ask for confirmation", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("record removed before confirmation", err)
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.sheet.Success("")
	if _, err := os.Stat(file); !os.IsNotExist(err) || d.Masks.Data != nil || len(d.maskBefore) != 0 || d.maskMenu.Search != "" || d.maskFilter.Blocked {
		t.Fatal("cleared records or filters still visible", err)
	}
}

func TestMaskNoticeTarget(t *testing.T) {
	testenv.IsolateMagpie(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	want, finish := maskrec.Hold(maskrec.Record{N: 1, Model: "pending"})
	defer finish("", "")
	records, more := maskRecords(t.Context(), core.MaskTarget{Key: want.Key}, 0, maskrec.Filter{}, "")
	if more || len(records) != 1 || records[0].Key != want.Key {
		t.Fatal("a notice for a request in flight must address its held record")
	}
	finish("local", "chosen")
	for range 55 {
		maskrec.Add(maskrec.Record{N: 1})
	}
	records, more = maskRecords(t.Context(), core.MaskTarget{Key: want.Key}, 0, maskrec.Filter{}, "")
	if more || len(records) != 1 || records[0].Model != "chosen" {
		t.Fatal("lost a notice target beyond the first page")
	}
	if records, more := maskRecords(t.Context(), core.MaskTarget{}, 0, maskrec.Filter{}, ""); len(records) != 50 || !more {
		t.Fatal("could not return to the full log")
	}
}

func TestMaskSearchAcrossPages(t *testing.T) {
	testenv.IsolateMagpie(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	const agent = "search-fixture"
	for i := range 115 {
		maskrec.Add(maskrec.Record{
			Agent: agent, Model: "trial", Route: int64(61000 + i), Blocked: i%2 == 0, N: 1,
			Values: []maskrec.Value{{Kind: "EMAIL", Placeholder: fmt.Sprintf("{{EMAIL_%04d}}", i), N: 1}},
		})
	}
	find := func(before int64, term string) ([]maskrec.Record, bool) {
		t.Helper()
		return maskRecords(t.Context(), core.MaskTarget{}, before, maskrec.Filter{Agent: agent, Blocked: true}, term)
	}
	first, more := find(0, "邮箱")
	if len(first) != maskPageSize || !more {
		t.Fatal("missing first page of matches", len(first), more)
	}
	next, more := find(first[len(first)-1].Key, "邮箱")
	if len(next) != 8 || more || next[0].Key >= first[len(first)-1].Key {
		t.Fatal("wrong filtered page boundary", len(next), more)
	}
	for _, term := range []string{"email_0000", "#61000"} {
		if hits, more := find(0, term); more || len(hits) != 1 || hits[0].Route != 61000 {
			t.Fatal("missing record beyond the first page", term)
		}
	}
	if hits, _ := find(0, "EMAIL_0001"); len(hits) != 0 {
		t.Fatal("search lost the blocked filter")
	}
	target, more := maskRecords(t.Context(), core.MaskTarget{Route: 61001}, 0, maskrec.Filter{Blocked: true}, "other")
	if len(target) != 1 || more || target[0].Route != 61001 {
		t.Fatal("trace link failed to locate the exact record")
	}
	private := maskrec.Record{Sent: "hidden", Snips: map[string]string{"sample": "hidden"}, Values: []maskrec.Value{{Head: "hidden"}}}
	if maskMatches(private, "hidden") {
		t.Fatal("search accessed private text")
	}
	for term, r := range map[string]maskrec.Record{
		"替换 2 处": {N: 2},
		"已拦截":    {Blocked: true},
		"仅提醒":    {Values: []maskrec.Value{{Action: "warn", N: 2}}},
	} {
		if !maskMatches(r, term) || maskNote(r) != term {
			t.Fatal("record status not searchable", term)
		}
	}
}

func TestMaskSearchEmpty(t *testing.T) {
	widgets.LoadDesign()
	d := Inspector{Runtime: &core.Runtime{ContentWidth: 536}}
	d.maskMenu.Search, d.maskBefore = "before", []int64{9}
	v := MaskView{}
	tt := ui.NewTester(func(c *ui.Context) {
		d.MaskShortcuts(c)
		ui.Column(c).Fill().Children(func() { d.MaskPage(c, &v) })
	}, 536, 255)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("more")
	if !tt.Focused("搜索脱敏记录") || d.maskMenu.Search == "before" || len(d.maskBefore) != 0 {
		t.Fatal("search disappeared or failed to reset the page on empty results")
	}
	tt.Key(0, ui.KeyEscape)
	if d.maskMenu.Search != "" {
		t.Fatal("escape left a stale search")
	}
}
