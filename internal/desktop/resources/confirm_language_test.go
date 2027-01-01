package resources

import (
	"strings"
	"testing"
	"unicode"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestLanguageChangeKeepsMCPApprovalBoundToDestination(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	e := newServerEditor(&library.Server{Name: "test", Transport: "http", URL: "https://old.invalid", OAuth: &library.OAuthApp{ClientID: "fixture"}})
	e.transport, e.address = "sse", "https://new.invalid"
	e.approved = e.change()
	for _, lang := range []string{"en", "de", "ko"} {
		i18n.Set(lang)
		warning := e.change().warning()
		if !strings.Contains(warning, "SSE") || !strings.Contains(warning, "OAuth") || !strings.Contains(warning, "\n") || strings.ContainsFunc(warning, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Fatalf("%s: missing credential or OAuth warning %q", lang, warning)
		}
		if e.confirmationIssue() != "" {
			t.Fatal("language invalidated approval")
		}
	}
	e.address = "https://other.invalid"
	if e.confirmationIssue() == "" {
		t.Fatal("approval reused for a different endpoint")
	}
}
