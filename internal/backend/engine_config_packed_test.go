//go:build packedassets

package backend

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestEngineProviderFields(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{
		"future":{"amount":9007199254740993},
		"providers":[
			{"id":"one","name":"One","chat":"https://one.invalid/v1","key":"primary","future":"one","models":["before"],
			 "windowRequests":37,"windowMinutes":300,"accountCapModels":{"fixture":["before"]},
			 "keys":[{"key":"a","future":"alpha"},{"key":"b","future":"beta"},{"key":"c","future":"gamma"}]},
			{"id":"two","name":"Two","future":"two"}
		],
		"groups":[{"id":"pair","name":"Pair","members":["one/before"],"future":"pair"}]
	}`)
	path := provider.Path()
	if err := os.WriteFile(path, append([]byte("\xef\xbb\xbf"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	ps, err := provider.Stored()
	if err != nil || len(ps) != 2 {
		t.Fatal("read fixture", err)
	}
	p := ps[0]
	p.Models = []string{"after"}
	if err := provider.SavePicks(p); err != nil {
		t.Fatal(err)
	}
	p.Keys = []provider.KeyAccount{p.Keys[2], p.Keys[0], {Key: "new"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.Rename("one", "renamed"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Future    struct{ Amount uint64 }
		Providers []struct {
			ID                            string
			Future                        string
			Models                        []string
			Keys                          []struct{ Key, Future string }
			WindowRequests, WindowMinutes int
			AccountCapModels              map[string][]string
		}
		Groups []struct{ Future string }
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Providers) != 2 || got.Providers[0].ID != "renamed" {
		t.Fatal("unexpected provider list", got)
	}
	saved := got.Providers[0]
	if models := saved.AccountCapModels["fixture"]; len(models) != 1 || models[0] != "before" || saved.WindowRequests != 37 || saved.WindowMinutes != 300 {
		t.Error("model selection or rename lost provider limits")
	}
	if got.Future.Amount != 9007199254740993 || got.Providers[0].Future != "one" ||
		got.Providers[1].Future != "two" || len(got.Groups) != 1 || got.Groups[0].Future != "pair" {
		t.Error("lost unknown provider or group fields", got)
	}
	keys := got.Providers[0].Keys
	if len(keys) != 3 || keys[0].Key != "c" || keys[0].Future != "gamma" || keys[1].Key != "a" || keys[1].Future != "alpha" ||
		keys[2].Key != "new" || keys[2].Future != "" || len(got.Providers[0].Models) != 1 || got.Providers[0].Models[0] != "after" {
		t.Error("wrong models or per-key fields", got)
	}
}

func TestEngineSettingsFields(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	path := settings.Path()
	data := []byte(`{"future":9007199254740993,"sessionReads":{"asked":true,"future":"nested"},"port":17482,"emptyMemberLimit":4,
		"unmaskedProjects":["C:\\sample"],"redactModelStrict":true,"desktopSessions":true}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	save := func() error {
		return settings.Edit(func(s *settings.Settings) error {
			s.Port = 0
			return nil
		})
	}
	for _, damage := range [][]byte{nil, make([]byte, 32)} {
		if damage != nil {
			if err := os.WriteFile(path, damage, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := save(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Port                               *int
			Future                             uint64
			SessionReads                       struct{ Future string }
			EmptyMemberLimit                   int
			UnmaskedProjects                   []string
			RedactModelStrict, DesktopSessions bool
		}
		if err := json.Unmarshal(b, &got); err != nil || got.Future != 9007199254740993 || got.SessionReads.Future != "nested" || got.Port != nil {
			t.Errorf("wrong fields after edit (recovery=%t): %+v %v", damage != nil, got, err)
		}
		if got.EmptyMemberLimit != 4 || len(got.UnmaskedProjects) != 1 || got.UnmaskedProjects[0] != "C:\\sample" || !got.RedactModelStrict || !got.DesktopSessions {
			t.Errorf("lost 8292 settings after edit (recovery=%t)", damage != nil)
		}
	}
	if backup, err := os.ReadFile(lastgood.Bak(path)); err != nil || !bytes.Equal(backup, data) {
		t.Fatal("lost last good copy", err)
	}
	broken := []byte(`{"unfinished":`)
	if err := os.WriteFile(path, broken, 0600); err != nil {
		t.Fatal(err)
	}
	if err := save(); err == nil {
		t.Fatal("overwrote unfinished manual edit")
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, broken) {
		t.Fatal("changed unfinished manual edit", err)
	}
}
