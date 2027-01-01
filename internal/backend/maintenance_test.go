package backend

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func maintenanceTestDir(t *testing.T) string {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	dir, err := datadir.ConfigDir()
	if err != nil || filepath.Dir(dir) != root && filepath.Dir(dir) != os.Getenv("XDG_CONFIG_HOME") {
		t.Fatalf("maintenance preferences must be isolated, got %q (%v)", dir, err)
	}
	state, err := datadir.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMaintenanceGatewayLifecycle(t *testing.T) {
	maintenanceTestDir(t)
	started := make(chan struct{}, 4)
	var stopped atomic.Int32
	m := Maintenance{kind: "fixture", run: func(ctx context.Context) {
		started <- struct{}{}
		<-ctx.Done()
		stopped.Add(1)
	}}
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("keeper failed to respond")
		}
	}
	serve := func() func() {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); m.serve(ctx) }()
		return func() { cancel(); wait(done) }
	}
	allowed, enable, err := m.Preference()
	if err != nil || allowed {
		t.Fatalf("upgrade must opt out: %t %v", allowed, err)
	}
	stop := serve()
	if err := enable(true); err != nil {
		t.Fatal(err)
	}
	wait(started)
	if err := enable(false); err == nil {
		t.Fatal("accepted stale edit")
	}
	allowed, disable, err := m.Preference()
	if err != nil || !allowed {
		t.Fatalf("permission was not saved: %v", err)
	}
	if err := disable(false); err != nil {
		t.Fatal(err)
	}
	if stopped.Load() != 1 {
		t.Fatal("disable returned while keeper was running")
	}
	if err := enable(true); err != nil {
		t.Fatal(err)
	}
	wait(started)
	stop()
	if stopped.Load() != 2 {
		t.Fatal("gateway returned while keeper was running")
	}
	stop = serve()
	wait(started)
	stop()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.serve(ctx)
	if stopped.Load() != 3 || len(started) != 0 {
		t.Fatal("cancelled gateway unexpectedly started a job")
	}
}

func TestMaintenanceProfileAndCorruption(t *testing.T) {
	dir := maintenanceTestDir(t)
	m := Maintenance{kind: "fixture", run: func(context.Context) { t.Error("unexpected maintenance") }}
	_, set, err := m.Preference()
	if err != nil {
		t.Fatal(err)
	}
	if err := set(true); err != nil {
		t.Fatal(err)
	}
	_, stale, err := m.Preference()
	if err != nil {
		t.Fatal(err)
	}
	other := Maintenance{kind: "other"}
	if allowed, _, err := other.Preference(); err != nil || allowed {
		t.Fatal("other client inherited permission")
	}
	file := filepath.Join(dir, "storage.json")
	const second = `{"active":"0123456789abcdef","profiles":[{"id":"0123456789abcdef","name":"second"}]}`
	if err := os.WriteFile(file, []byte(second), 0600); err != nil {
		t.Fatal(err)
	}
	if allowed, _, err := m.Preference(); err != nil || allowed {
		t.Fatal("other profile inherited permission")
	}
	if err := stale(false); err == nil {
		t.Fatal("edit crossed profiles")
	}
	bad := filepath.Join(dir, "maintenance-0123456789abcdef.json")
	if err := os.WriteFile(bad, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if allowed, _, err := m.Preference(); err == nil || allowed {
		t.Fatal("corrupt permission accepted")
	}
	if b, err := os.ReadFile(bad); err != nil || string(b) != "{" {
		t.Fatal("corrupt permission was overwritten")
	}
}

func TestMaintenanceDisableWaitsForFinalWrite(t *testing.T) {
	maintenanceTestDir(t)
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m := Maintenance{kind: "slow", run: func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
	}}
	_, enable, err := m.Preference()
	if err != nil {
		t.Fatal(err)
	}
	if err := enable(true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.serve(ctx)
	}()
	released := false
	defer func() {
		if !released {
			close(release)
		}
		cancel()
		<-done
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no initial pass")
	}
	_, disable, err := m.Preference()
	if err != nil {
		t.Fatal(err)
	}
	disabled := make(chan error, 1)
	go func() { disabled <- disable(false) }()
	select {
	case <-cancelled:
	case err := <-disabled:
		t.Fatal("returned before cancellation", err)
	case <-time.After(5 * time.Second):
		t.Fatal("missing cancellation")
	}
	select {
	case <-disabled:
		t.Fatal("reported success during the final write")
	default:
	}
	close(release)
	released = true
	select {
	case err := <-disabled:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("disable did not complete")
	}
}
