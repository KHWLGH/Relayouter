//go:build packedassets

package resources

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type skillSourceTransport func(*http.Request) (*http.Response, error)

func (f skillSourceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSkillCheckCancellationAndRetry(t *testing.T) {
	isolateResources(t)
	src := &library.Source{Kind: "github", Repo: "example/skill-check"}
	s := &library.Skill{Name: "fixture", Commit: "old", Source: src}
	catalog := &library.Library{Skills: []*library.Skill{s}}
	writeCatalog(t, catalog)
	d := &Library{Runtime: &core.Runtime{}, skillChecks: []skillCheck{{installed: "previous"}}}
	orig := http.DefaultTransport
	defer func() { http.DefaultTransport = orig }()
	started := make(chan struct{}, 1)
	stopped := make(chan struct{}, 1)
	http.DefaultTransport = skillSourceTransport(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-r.Context().Done()
		stopped <- struct{}{}
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := d.runSkillCheck(ctx, "")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no repository request")
	}
	if !trashMu.TryLock() {
		t.Fatal("network check blocks Library operations")
	}
	trashMu.Unlock()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("check not canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("panel still blocked")
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("request still active")
	}
	// Wait for the worker to exit before replacing its transport. A retry
	// queued behind a stuck filesystem read also has a bounded wait.
	select {
	case skillScanSlot <- struct{}{}:
	case <-time.After(2 * time.Second):
		t.Fatal("scan did not release its slot")
	}
	short, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	_, err := d.runSkillCheck(short, "")
	<-skillScanSlot
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal("missing timeout message", err)
	}
	http.DefaultTransport = skillSourceTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"tree":[]}`
		if strings.HasSuffix(r.URL.Path, "/commits") {
			body = `[{"sha":"new"}]`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	sheet, err := d.runSkillCheck(t.Context(), "fixture")
	if err != nil || sheet == nil || sheet.Submit != "更新技能" || sheet.Apply == nil || sheet.SubmitLocal != nil {
		t.Fatal("retry did not open the requested skill for review", err)
	}
	if d.skillChecks[0].installed != "previous" {
		t.Fatal("late result replaced the report before opening")
	}
	sheet.Opened()
	if len(d.skillChecks) != 1 || d.skillChecks[0].check.Commit != "new" {
		t.Fatal("missing checked version")
	}
	got, err := storedLibrary()
	if err != nil || got.Skills[0].Commit != "old" {
		t.Fatal("check installed an update", err)
	}
}

func TestSkillCheckRejectsChangedCatalog(t *testing.T) {
	isolateResources(t)
	src := &library.Source{Kind: "github", Repo: "example/stale"}
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: "fixture", Commit: "old", Source: src}}})
	orig := http.DefaultTransport
	defer func() { http.DefaultTransport = orig }()
	started := make(chan struct{}, 1)
	resume := make(chan struct{})
	http.DefaultTransport = skillSourceTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/commits") {
			started <- struct{}{}
			<-resume
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"tree":[]}`)), Request: r}, nil
	})
	done := make(chan error, 1)
	go func() {
		_, err := checkSkillUpdates(t.Context())
		done <- err
	}()
	select {
	case <-started:
		writeCatalog(t, &library.Library{})
	case <-time.After(5 * time.Second):
		t.Error("no commit request")
	}
	close(resume)
	if err := <-done; !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale check accepted", err)
	}
}
