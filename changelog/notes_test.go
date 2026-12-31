package changelog

import (
	"os"
	"strings"
	"testing"
)

func TestHistoryMatchesIndex(t *testing.T) {
	data, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	index := strings.ReplaceAll(string(data), "\r\n", "\n")
	history := History()
	if len(history) == 0 || strings.Count(index, "\n## ") != len(history) {
		t.Fatal("version index and embedded history differ")
	}
	for _, r := range history {
		heading := "## [" + r.Version + "]" + strings.TrimPrefix(r.Title, r.Version)
		_, rest, ok := strings.Cut(index, heading+"\n")
		if !ok || !strings.HasPrefix(r.Title, r.Version+" - ") {
			t.Fatalf("missing or out-of-order heading %q", heading)
		}
		index = rest
		for _, lang := range []string{"zh-CN", "en-US"} {
			path := r.Version + "/" + lang + ".md"
			content, err := files.ReadFile(path)
			title, body := splitNote(string(content))
			if err != nil || title != r.Title || body == "" || !strings.Contains(index, "(changelog/"+path+")") {
				t.Errorf("check the index, date and body of %s", path)
			}
		}
	}
}
