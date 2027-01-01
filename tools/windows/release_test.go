package windows

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestReleaseRequiresDispatch(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On map[string]any
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	// Publishing a draft pushes a tag. Even an early exit on that event
	// would enqueue a second run in the release concurrency group.
	if _, ok := workflow.On["workflow_dispatch"]; !ok || len(workflow.On) != 1 {
		t.Fatalf("expected manual release only, got %v", workflow.On)
	}
}

func TestReleasePreflight(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows release script")
	}
	// Stand in for the paginated CLI result. Never contact GitHub or write
	// to the parent job's output and summary files.
	const check = `
$ErrorActionPreference = 'Stop'
$tag = 'v' + (& ./version.ps1)
function gh {
    if ($args[0] -ne 'api' -or '--paginate' -notin $args) { throw 'Unexpected gh command' }
    if ($env:TEST_PUBLISHED -eq 'error') { throw 'Release lookup failed' }
    "$tag-preview.1"
    if ($env:TEST_PUBLISHED -eq 'yes') { $tag }
}
./release.ps1 -CheckMode $env:TEST_MODE
`
	for _, tc := range []struct {
		mode, published, event, ref, want string
	}{
		{"draft", "no", "workflow_dispatch", "refs/heads/main", "build=true"},
		{"local", "no", "workflow_dispatch", "refs/heads/main", "build=true"},
		{"draft", "yes", "workflow_dispatch", "refs/heads/main", "build=false"},
		{"local", "yes", "workflow_dispatch", "refs/heads/main", "build=false"},
		{"verify", "error", "workflow_dispatch", "refs/heads/main", "build=true"},
		{"draft", "error", "workflow_dispatch", "refs/heads/main", ""},
		{"local", "no", "workflow_dispatch", "refs/tags/v0.2.0", ""},
		{"draft", "no", "push", "refs/heads/main", ""},
		{"local", "no", "push", "refs/tags/v0.2.0", ""},
	} {
		t.Run(tc.mode+"-"+tc.published+"-"+tc.event+"-"+tc.ref, func(t *testing.T) {
			dir := t.TempDir()
			output := filepath.Join(dir, "output")
			summary := filepath.Join(dir, "summary")
			cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", check)
			cmd.Env = append(os.Environ(), "GITHUB_REPOSITORY=KHWLGH/Relayouter",
				"GITHUB_EVENT_NAME="+tc.event, "GITHUB_REF="+tc.ref,
				"GITHUB_OUTPUT="+output, "GITHUB_STEP_SUMMARY="+summary,
				"TEST_PUBLISHED="+tc.published, "TEST_MODE="+tc.mode)
			log, err := cmd.CombinedOutput()
			got, readErr := os.ReadFile(output)
			if tc.want == "" {
				if err == nil || !os.IsNotExist(readErr) {
					t.Fatalf("expected failure without output, got %q, %s", got, log)
				}
			} else if err != nil || readErr != nil || strings.TrimSpace(string(got)) != tc.want {
				t.Fatalf("wanted %q, got %q (%v, %v)\n%s", tc.want, got, err, readErr, log)
			}
			if tc.want == "build=false" {
				if msg, err := os.ReadFile(summary); err != nil || !strings.Contains(string(msg), "already published") {
					t.Errorf("missing skip reason: %q (%v)", msg, err)
				}
			}
		})
	}
}
