package history

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func longConversation(t *testing.T) sessions.Session {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	if sessions.ClaudeDir() != root {
		t.Fatal("expected isolated session directory")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true}}
	}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "projects", "-demo")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	const id = "10000001-2222-3333-4444-555555555558"
	file, err := os.Create(filepath.Join(folder, id+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	start := time.Now().Add(-time.Hour)
	for i := range 68 {
		content := strings.Repeat("a", 7600)
		switch i {
		case 0, 61, 66:
			content = fmt.Sprintf("命中位置 %d", i)
		case 62:
			content = strings.Repeat("文", 8700) + "隐藏匹配"
		}
		record := map[string]any{"type": "user", "uuid": fmt.Sprintf("part-%d", i), "sessionId": id, "timestamp": start.Add(time.Duration(i) * time.Second).UTC(), "cwd": "/demo", "message": map[string]string{"role": "user", "content": content}}
		if err := encoder.Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	s, ok := sessions.Find("claude", id)
	if !ok {
		t.Fatal("fixture was not listed")
	}
	return s
}

func TestTranscriptAcrossChunks(t *testing.T) {
	s := longConversation(t)
	doc, err := ReadSessionTranscript(t.Context(), stats.SessionID(s.Agent, s.ID), s, 0, "", "")
	if err != nil || doc.Next() == 0 || len(doc.Parts) >= 61 {
		t.Fatal("expected a first chunk", err)
	}
	for _, test := range []struct {
		phrase              string
		anchor, delta, want int
	}{
		{"命中位置", 0, 1, 61}, {"命中位置", 61, 1, 66}, {"命中位置", 66, 1, 0},
		{"命中位置", 0, -1, 66}, {"命中位置", 61, -1, 0}, {"命中位置", 66, -1, 61},
		{"隐藏匹配", -1, 1, 62},
	} {
		hit, err := seekMessage(t.Context(), s, "", doc, test.phrase, test.anchor, test.delta)
		if err != nil {
			t.Fatal(err)
		}
		if hit.page.From+hit.part != test.want || hit.page.TurnsBefore != hit.page.From || !strings.Contains(hit.page.Parts[hit.part].Text, test.phrase) {
			t.Fatalf("anchor %d step %d: got offset %d part %d", test.anchor, test.delta, hit.page.From, hit.part)
		}
		if test.want == 62 && messageExcerpt(hit.page.Parts[hit.part].Text, test.phrase).Match != "隐藏匹配" {
			t.Fatal("match beyond the display cutoff was not brought into view")
		}
		doc = hit.page
	}
	if _, err := seekMessage(t.Context(), s, "", doc, "没有结果", -1, 1); err == nil {
		t.Fatal("missing text produced a match")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := seekMessage(ctx, s, "", doc, "命中位置", -1, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSessionArchive(t *testing.T) {
	s := longConversation(t)
	s.Title = "../项目: 测试/同名?"
	list := []sessions.Session{s, s}
	dir := t.TempDir()
	path := filepath.Join(dir, "chosen.zip")
	if err := writeSessionArchive(t.Context(), list, true, path, nil); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != 2 || reader.File[0].Name == reader.File[1].Name {
		t.Fatal("lost duplicate titles")
	}
	for _, entry := range reader.File {
		if strings.ContainsAny(entry.Name, "/\\:*?") || !strings.HasSuffix(entry.Name, ".md") {
			t.Fatal(entry.Name)
		}
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || !strings.Contains(string(b), "命中位置 66") || !strings.Contains(string(b), "隐藏匹配") {
			t.Fatal("incomplete export", err)
		}
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = writeSessionArchive(ctx, list, false, path, func(i int) {
		if i == 1 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	list[1].ID = "missing"
	if err := writeSessionArchive(t.Context(), list, false, path, nil); err == nil {
		t.Fatal("missing session exported")
	}
	after, err := os.ReadFile(path)
	all, _ := os.ReadDir(dir)
	if err != nil || string(before) != string(after) || len(all) != 1 {
		t.Fatal("failed export affected destination", err)
	}
}
