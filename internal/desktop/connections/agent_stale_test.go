package connections

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentChoiceDependencies(t *testing.T) {
	testenv.IsolateAccounts(t)
	model := widgets.Item{ID: "model", Note: "first"}
	pick := agent.Option{Value: "second", Ref: "local/model", Direct: "Local", Via: true}
	info := AgentInfo{
		ID: "fixture", Connected: true,
		Fields:  []widgets.Item{model, {ID: "login", Note: "api"}, {ID: "scope"}, {ID: "provider", Note: "local"}},
		Options: map[string][]agent.Option{"model": {pick}},
	}
	var writes int
	current := pick
	values := map[string]string{"login": "api", "scope": "", "provider": "local"}
	live := &agent.Agent{ID: info.ID, Joined: func() bool { return true }, Fields: []agent.Field{{
		Key: "model", Get: func() string { return model.Note },
		Options: func(map[string]string) []agent.Option { return []agent.Option{current} },
		Rewire:  func(string) error { writes++; return nil },
	}}}
	for _, key := range []string{"login", "scope", "provider"} {
		live.Fields = append(live.Fields, agent.Field{Key: key, Get: func() string { return values[key] }})
	}
	reject := func(change string) {
		t.Helper()
		before := writes
		if err := saveAgentChoice(live, info, model, pick.Value); !errors.Is(err, core.ErrChanged) || writes != before {
			t.Errorf("accepted changed %s, writes %d, error %v", change, writes-before, err)
		}
	}
	for _, field := range info.Fields[1:] {
		values[field.ID] = "changed"
		reject(field.ID)
		values[field.ID] = field.Note
	}
	current.Ref = "other/model"
	reject("ref")
	current = pick
	current.Direct = "Other"
	reject("direct")
	current = pick
	current.Via = false
	reject("via")
	current = pick
	current.Label = "Updated label"
	if err := saveAgentChoice(live, info, model, pick.Value); err != nil || writes != 1 {
		t.Fatal("valid selection did not write exactly once", err)
	}
}

func TestAgentPickerRefresh(t *testing.T) {
	widgets.LoadDesign()
	for _, branded := range []bool{true, false} {
		d := Manager{Runtime: &core.Runtime{}}
		d.Agents.Data = &AgentCatalog{}
		var selected string
		var option *agent.Option
		if branded {
			option = &agent.Option{Value: "current", Ref: "local/current"}
		}
		items := []widgets.NamedValue{{Value: "current", Name: "当前"}, {Value: "other", Name: "旧选项"}}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() {
				d.agentSelect(c, "主模型", "current", items, option, func(value string) { selected = value }).FillWidth()
			})
		}, 340, 240)
		open := func(label string) {
			t.Helper()
			if err := tt.Click("主模型"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(label) {
				t.Fatal("picker did not show", label)
			}
		}
		open("旧选项")
		d.Agents.Data = &AgentCatalog{}
		items[1].Name = "新选项"
		tt.Frame()
		if _, ok := tt.Find("选择主模型 other"); ok || selected != "" {
			t.Errorf("catalog refresh left stale picker open (branded %v)", branded)
			continue
		}
		open("新选项")
		if err := tt.Click("选择主模型 other"); err != nil || selected != "other" {
			t.Fatal("refreshed picker could not select the new option", err)
		}
	}
}

func TestAgentRestoreFileChanges(t *testing.T) {
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.toml")
	write := func(file, contents string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	removed := filepath.Join(dir, "obsolete.json")
	created := filepath.Join(dir, "restored.json")
	const before = "model = 'current'\nnote = 'one'\n"
	write(path, before)
	write(removed, "{}")
	var reads, unwired, left int
	live := &agent.Agent{
		ID: "fixture", Name: "Fixture", Path: path,
		Joined: func() bool { return true },
		Unwire: func() error { unwired++; return nil },
		Left:   func() error { left++; return nil },
	}
	target := "original"
	var failure error
	preview, err := newAgentRestore(live, func(*agent.Agent) ([]agent.FileChange, error) {
		reads++
		return []agent.FileChange{
			{Path: "~/agent/fixture.toml", Lines: []agent.LineDiff{
				{Op: "~", Was: "model = 'current'", Text: "model = '" + target + "'"},
			}},
			{Path: "~/agent/obsolete.json", Removed: true},
			{Path: "~/agent/restored.json", Created: true},
		}, failure
	})
	if err != nil || reads != 1 || preview.unavailable || len(preview.files) != 3 || strings.Contains(preview.files[0].Note, target) {
		t.Fatal("missing or unsanitized file preview", err)
	}
	reject := func(reason string) {
		t.Helper()
		previous := reads
		if !errors.Is(preview.disconnect(live), core.ErrChanged) || reads != previous+1 || unwired != 0 || left != 0 {
			t.Fatal("accepted stale restore", reason)
		}
	}
	write(path, "model = 'current'\nnote = 'two'\n")
	reject("non-displayed field changed, preview lines identical")
	write(path, before)
	write(removed, "[]")
	reject("contents of a file to be removed changed")
	write(removed, "{}")
	write(created, "{}")
	reject("file to be created already exists")
	if err := os.Remove(created); err != nil {
		t.Fatal(err)
	}
	target = "different"
	reject("restore value changed, summary identical")
	target = "original"
	failure = errors.New("fixture preview failed")
	reject("second preview failed")
	failure = nil
	previous := reads
	if err := preview.disconnect(live); err != nil || reads != previous+1 || unwired != 1 || left != 1 {
		t.Fatal("unchanged preview did not apply exactly once", reads, unwired, left, err)
	}
}

func (h *agentPageHost) Confirm(title, message, verb string, apply func() error) {
	h.sheet = core.Confirmation(title, message, verb, apply)
}

func TestAgentRestoreUnavailable(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	left := false
	live := &agent.Agent{ID: "fixture", Name: "Fixture", Left: func() error { left = true; return nil }}
	preview, err := readAgentRestore(live)
	if err != nil || !preview.unavailable || preview.disconnect(live) == nil || left {
		t.Fatal("failed preview allowed a disconnect")
	}
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	a := AgentInfo{ID: live.ID, Name: live.Name, Connected: true}
	sheet := d.unavailableRestore("断开接入", a, preview)
	if sheet.Apply != nil || sheet.SubmitLocal == nil || sheet.Submit != "重新预览" {
		t.Fatal("a failed preview should offer a retry")
	}
	tt := ui.NewTester(sheet.Body, 458, 255)
	if err := tt.Click("无预览断开…"); err != nil || host.sheet == nil || host.sheet.Submit != "确认无预览断开" || left {
		t.Fatal("missing separate confirmation", err)
	}
}

func TestAgentRestoreLinkedID(t *testing.T) {
	testenv.IsolateAccounts(t)
	linked := &agent.Agent{ID: "fixture#one", Name: "Fixture"}
	executed := false
	live := &agent.Agent{
		ID: "runner", OffTakes: func() []*agent.Agent { return []*agent.Agent{linked} },
		Native: &agent.NativeConnection{
			Disconnect: func() (*agent.DisconnectPlan, error) { return &agent.DisconnectPlan{}, nil },
			Execute:    func(*agent.DisconnectPlan) error { executed = true; return nil },
		},
	}
	preview, err := readAgentRestore(live)
	if err != nil {
		t.Fatal(err)
	}
	linked.ID = "fixture#two"
	if !errors.Is(preview.disconnect(live), core.ErrChanged) || executed {
		t.Fatal("different installation with the same display name was accepted")
	}
}
