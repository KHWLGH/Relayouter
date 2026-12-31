//go:build windows && smoke

package indexworker

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPackagedPrivateIndex(t *testing.T) {
	exe, err := filepath.Abs("../../dist/Relayouter.exe")
	if err != nil {
		t.Fatal(err)
	}
	root := testenv.IsolateAccounts(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	run := func() error {
		cmd := exec.CommandContext(ctx, exe, Command)
		cmd.Dir = root
		return cmd.Run()
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	s, err := datadir.Read()
	if err != nil || s.Active == datadir.Shared {
		t.Fatal("first launch", s, err)
	}
	if err := s.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(s.Dir(s.Active), "usage.jsonl")
	if err := os.Mkdir(broken, 0700); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || FailureMessage(err, "") == "" {
		t.Fatal("worker ignored active ledger", err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if now, err := datadir.Read(); err != nil || now.Pending != datadir.Shared || now.Active != s.Active {
		t.Fatal("worker consumed pending selection", now, err)
	}
}

// Magpie settles session permissions differently in a test process. Exercise
// the shipped binary with empty homes so the real first-run path is covered.
func TestPackagedIndex(t *testing.T) {
	exe, err := filepath.Abs("../../dist/Relayouter.exe")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, key := range []string{"USERPROFILE", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(key, root)
	}
	testenv.IsolateMagpie(t)
	s, err := datadir.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	logPath := usage.Path()
	if filepath.Dir(logPath) != filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "magpie") {
		t.Fatal("expected an isolated usage log")
	}
	launch := func() ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, Command)
		cmd.Dir = root
		return cmd.Output()
	}
	run := func() []stats.Update {
		t.Helper()
		output, err := launch()
		if err != nil {
			t.Fatalf("index worker: %v (%s)", err, FailureMessage(err, "unknown failure"))
		}
		var events []stats.Update
		decoder := json.NewDecoder(bytes.NewReader(output))
		for decoder.More() {
			var event stats.Update
			if err := decoder.Decode(&event); err != nil {
				t.Fatal(err)
			}
			events = append(events, event)
		}
		if len(events) == 0 || events[0].Watch == nil {
			t.Fatal("worker did not report watched sources")
		}
		return events
	}
	first := run()
	previews := 0
	for _, event := range first {
		if event.Page != nil {
			previews++
		}
	}
	if previews != len(usage.Periods) {
		t.Fatalf("got %d initial snapshots, want %d", previews, len(usage.Periods))
	}
	if events := run(); len(events) != 1 {
		t.Fatal("the second launch rebuilt an unchanged index")
	}
	// A directory in place of the log reproduces a read failure without
	// changing the permissions of any files on the machine.
	if err := os.Mkdir(logPath, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := launch(); err == nil || FailureMessage(err, "") == "" {
		t.Fatalf("expected a recognizable log read failure, got %v", err)
	}
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Provider: "sample", Model: "test", Status: 200, Input: 17, Output: 3})
	run()
	cache, err := stats.Open()
	if err != nil {
		t.Fatal(err)
	}
	index, err := cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	p, err := index.Read(t.Context(), stats.Query{Period: usage.All})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 1 || p.Sum.Tokens != 20 {
		t.Fatalf("incremental import: got %d requests, %d tokens", p.Total, p.Sum.Tokens)
	}
}
