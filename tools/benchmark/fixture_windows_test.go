package main

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Windows test runners may not have an IANA time zone database.
)

func TestStartupTodayRows(t *testing.T) {
	local := time.FixedZone("fixture", 8*3600)
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, local)
	start := day.Add(14*time.Hour + 35*time.Minute + 30*time.Second).UTC()
	for _, test := range []struct {
		start, now time.Time
		rows, want int
	}{
		{start, day.Add(15 * time.Hour), 100000, 52530},
		{start, day.Add(15 * time.Hour), 10000, 10000},
		{start, day.AddDate(0, 0, 1), 100000, 0},
		{start, day.AddDate(0, 0, -1), 100000, 0},
		{day.UTC(), day.Add(time.Second), 10000, 0},
		{day.Add(time.Second).UTC(), day.Add(time.Minute), 10000, 1},
	} {
		if got := startupTodayRows(test.rows, test.start, test.now); got != test.want {
			t.Errorf("started %v, now %v, rows %d: got %d, want %d", test.start, test.now, test.rows, got, test.want)
		}
	}
}

func TestStartupAfterSkippedMidnight(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	// The day began at 01:00 local time. The final fixture row is at 01:00:00.
	start := time.Date(2018, 11, 4, 1, 0, 1, 0, zone)
	if got := startupTodayRows(10000, start.UTC(), start.Add(time.Minute)); got != 1 {
		t.Fatalf("today's rows = %d, want 1", got)
	}
}

func TestIsolatedDesktopEnvironment(t *testing.T) {
	t.Setenv("ALLUSERSPROFILE", "host-profile")
	t.Setenv("ProgramData", "host-data")
	t.Setenv("RELAYOUTER_TEST_PRIVATE", "host-secret")
	t.Setenv("MYGO_GPU", "0")
	root := t.TempDir()
	env := map[string]string{}
	for _, entry := range environment(root, "127.0.0.1:1234") {
		key, value, ok := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if _, duplicate := env[key]; !ok || duplicate {
			t.Fatalf("malformed or repeated variable %q", key)
		}
		env[key] = value
	}
	for _, key := range []string{"ALLUSERSPROFILE", "PROGRAMDATA", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		if env[key] != root {
			t.Fatalf("%s is not isolated", key)
		}
	}
	for _, key := range []string{"RELAYOUTER_TEST_PRIVATE", "MYGO_GPU"} {
		if _, ok := env[key]; ok {
			t.Fatalf("inherited %s", key)
		}
	}
}
