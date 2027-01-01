package main

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func seedLedger(path string, rows int, end time.Time) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	out := bufio.NewWriter(file)
	for i := range rows {
		at := end.Add(-time.Duration(rows-i) * time.Second).Format(time.RFC3339)
		fmt.Fprintf(out, `{"t":"%s","agent":"codex","provider":"localtest","model":"demo","status":200,"in":%d,"out":32,"cache_read":0,"cache_write":0}`+"\n", at, 100+i%200)
	}
	return out.Flush()
}

// Copy only the binary, never the user's data. Check the exact bytes executed.
func copyExecutable(src, dst, expected string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != expected {
		return fmt.Errorf("binary changed while copying %s", src)
	}
	return closeErr
}

func prepare(root, app string, binary executable, providerURL string, results *report) (string, error) {
	data := filepath.Join(root, "data")
	exe := filepath.Join(root, "magpie.exe")
	files := map[string]string{".portable": ""}
	if app == "relayouter" {
		exe = filepath.Join(root, "Relayouter.exe")
		files["portable.txt"] = ""
		files["data/storage.json"] = `{"active":"0000000000000001","profiles":[{"id":"0000000000000001","name":"Benchmark"}]}`
		files["data/window.json"] = `{"Updates":{"Manual":true}}`
		data = filepath.Join(data, "profiles", "0000000000000001", "data")
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return "", err
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			return "", err
		}
	}
	settings := fmt.Sprintf(`{"openInTray":%t,"tray":"window","lightweight":%t,"noAutoUpdate":true,"noWSLAgents":true,"noAccountDiscovery":true,"noStats":true,"noUsageStats":true,"agentOrder":["codex"]}`, results.Mode != "Startup", app == "light")
	providers := fmt.Sprintf(`{"providers":[{"id":"localtest","name":"Local","chat":"%s/v1","key":"sample-key","models":["demo"],"noBalanceProbe":true}]}`, providerURL)
	if err := os.WriteFile(filepath.Join(data, "settings.json"), []byte(settings), 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(data, "providers.json"), []byte(providers), 0600); err != nil {
		return "", err
	}
	if err := seedLedger(filepath.Join(data, "usage.jsonl"), results.Rows, results.Started); err != nil {
		return "", err
	}
	return exe, copyExecutable(binary.path, exe, binary.SHA256)
}

func environment(root, addr string) []string {
	// Use a positive list. In particular do not inherit any CI tokens, model
	// credentials, user plugin paths or keychain settings from the caller.
	env := []string{
		"PATH=" + filepath.Join(os.Getenv("SystemRoot"), "System32"),
		"MAGPIE_ADDR=" + addr, "MAGPIE_NO_KEYCHAIN=1", "MAGPIE_NO_ACCOUNTS=1", "MAGPIE_NO_STATS=1",
		"MAGPIE_NO_INSTALL=1", "MAGPIE_NO_SHORTCUT=1",
		"MAGPIE_PARTNERS=off", "DO_NOT_TRACK=1", "OTEL_SDK_DISABLED=true", "RELAYOUTER_NO_CODEX_RESTART=1",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=NUL", "XDG_RUNTIME_DIR=.",
		"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=127.0.0.1,localhost",
		"WEBVIEW2_USER_DATA_FOLDER=" + filepath.Join(root, "webview"),
		"CODEX_HOME=" + filepath.Join(root, ".codex"), "CLAUDE_CONFIG_DIR=" + filepath.Join(root, ".claude"),
	}
	for _, name := range []string{"SystemRoot", "WINDIR", "ComSpec", "OS", "PROCESSOR_ARCHITECTURE", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	// Some Windows GPU drivers change shader compilation and memory
	// behavior when ALLUSERSPROFILE is absent. Keep both aliases equal
	// and private to this trial, even when the host values differ.
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "HOME", "USERPROFILE", "TEMP", "TMP", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "ProgramData", "ALLUSERSPROFILE", "PUBLIC"} {
		env = append(env, name+"="+root)
	}
	return env
}
