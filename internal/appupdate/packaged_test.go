//go:build windows && smoke

package appupdate

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

var releaseVersion = flag.String("release-version", "", "expected Relayouter product version")

type feedTransport func(*http.Request) (*http.Response, error)

func (f feedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Exercise the production MyGo linker flags, including GitHub's preview
// tag resolution, without contacting the release server.
func TestPackagedFeed(t *testing.T) {
	if *releaseVersion == "" || runtime.GOARCH != "amd64" {
		t.Skip("run build.ps1 -Task Smoke on Windows amd64")
	}
	testenv.IsolateAccounts(t)
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	version, preview := mygo.App.Version(), mygo.Updater.Prereleases()
	t.Cleanup(func() {
		mygo.App.SetVersion(version)
		mygo.Updater.SetPrereleases(preview)
		mygo.Updater.SetHTTPClient(nil)
	})
	Configure("0.1.0")
	if Feed == "" || !mygo.Updater.Enabled() {
		t.Fatal("packaged updater disabled")
	}
	if Repository != "" && Feed != ProjectURL()+"/releases/latest/download/update-windows-amd64.json" {
		t.Fatal("unexpected GitHub feed", Feed)
	}
	for _, tc := range []struct {
		version string
		preview bool
		want    string
	}{
		{"0.1.0", false, ""},
		{"0.1.1", false, "0.1.1"},
		{"0.1.1-preview.1", false, ""},
		{"0.1.1-preview.1", true, "0.1.1-preview.1"},
		{"", false, ""},
	} {
		manifestURL := Feed
		if tc.preview && Repository != "" {
			manifestURL = ProjectURL() + "/releases/download/v" + tc.version + "/update-windows-amd64.json"
		}
		transport := feedTransport(func(req *http.Request) (*http.Response, error) {
			var body string
			switch {
			case req.URL.String() == manifestURL:
				body = fmt.Sprintf(`{"version":%q,"notes":"更新","url":"https://example.org/update.tar.gz","signature":"test"}`, tc.version)
			case tc.preview && req.URL.Host == "api.github.com" && req.URL.Path == "/repos/"+Repository+"/releases":
				body = fmt.Sprintf(`[{"tag_name":"v%s","prerelease":true},{"tag_name":"v0.1.0"}]`, tc.version)
			default:
				t.Fatalf("unexpected request %s", req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		mygo.Updater.SetHTTPClient(&http.Client{Transport: transport})
		up, err := Check(t.Context(), tc.preview)
		if (err != nil) != (tc.version == "") || (up != nil) != (tc.want != "") {
			t.Fatalf("version %q preview %v: update %v, error %v", tc.version, tc.preview, up, err)
		}
		if up != nil && (up.Version != tc.want || up.Notes != "更新") {
			t.Fatalf("unexpected update %q %q", up.Version, up.Notes)
		}
	}
}

func TestPackagedMetadata(t *testing.T) {
	version := *releaseVersion
	if version == "" {
		t.Skip("run build.ps1 -Task Smoke to check the packaged version")
	}
	path := filepath.Join("..", "..", "dist", "Relayouter.exe")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "Relayouter.exe")
	if err := os.WriteFile(exe, original, 0700); err != nil {
		t.Fatal(err)
	}
	if !matchesVersion(exe, version) || matchesVersion(exe, "invalid") {
		t.Fatal("version mismatch", version)
	}
	failed := version + "-failed"
	if _, err := keepPrevious(exe, version, failed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("failed release"), 0700); err != nil {
		t.Fatal(err)
	}
	if p, _, _, err := startup(exe, failed); err != nil || p == nil {
		t.Fatal("first start", err)
	}
	if _, again, _, err := startup(exe, failed); err != nil || !again || !matchesVersion(exe, version) {
		t.Fatal("startup failure was not rolled back", err)
	}
	if _, again, skipped, err := startup(exe, version); err != nil || again || skipped != failed {
		t.Fatal("restored launch", err)
	}
}
