package appupdate

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// This directory is outside MyGo's .old-<pid> cleanup. Only the main
// window holding the single instance lock may decide how a launch went.
type Previous struct {
	dir      string
	From, To string
	Digest   [sha256.Size]byte
}

func (p Previous) program() string { return filepath.Join(p.dir, "Relayouter.exe") }

func (p Previous) remove() {
	for _, name := range []string{"started", "release.json", "Relayouter.exe"} {
		os.Remove(filepath.Join(p.dir, name))
	}
	os.Remove(p.dir)
}

func matchesVersion(path, want string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	resources, err := winres.LoadFromEXESingleType(f, winres.RT_VERSION)
	if err != nil {
		return false
	}
	info, err := version.FromBytes(resources.Get(winres.RT_VERSION, winres.ID(1), version.LangNeutral))
	if err != nil {
		return false
	}
	values := info.Table()[version.LangNeutral]
	return values != nil && (*values)[version.ProductName] == "Relayouter" && (*values)[version.ProductVersion] == want
}

func keepPrevious(exe, from, to string) (*Previous, error) {
	in, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	// Publish the backup and its recovery record together. An interrupted
	// copy must not block the next upgrade or look like a pending launch.
	dir := filepath.Dir(exe)
	dest := filepath.Join(dir, ".relayouter-previous")
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("旧版程序目录已被占用")
	}
	stage, err := os.MkdirTemp(dir, ".relayouter-backup-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	p := &Previous{dir: stage, From: from, To: to}
	out, err := os.OpenFile(p.program(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, sum), in)
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return nil, err
	}
	copy(p.Digest[:], sum.Sum(nil))
	data, err := json.Marshal(p)
	if err == nil {
		err = os.WriteFile(filepath.Join(p.dir, "release.json"), data, 0600)
	}
	if err != nil {
		return nil, err
	}
	if err := os.Rename(stage, dest); err != nil {
		return nil, err
	}
	p.dir = dest
	return p, nil
}

func (p Previous) restore(exe string) error {
	f, err := os.Open(p.program())
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	f.Close()
	if err != nil || p.Digest != [sha256.Size]byte(sum.Sum(nil)) || !matchesVersion(p.program(), p.From) {
		return errors.New("旧版程序校验失败")
	}
	// A running Windows executable can be renamed but not overwritten.
	aside := filepath.Join(filepath.Dir(exe), fmt.Sprintf(".Relayouter.failed.old-%d", os.Getpid()))
	if _, err := os.Lstat(aside); !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法暂存失败的版本")
	}
	if err := os.Rename(exe, aside); err != nil {
		return err
	}
	if err := os.Rename(p.program(), exe); err != nil {
		return errors.Join(err, os.Rename(aside, exe))
	}
	os.Remove(aside)
	// The restored version consumes the marker, then ignores this release.
	return nil
}

// Start runs before backend initialization. A second start without Confirm
// means that the first one exited before the desktop finished booting.
func Start(current string) (pending *Previous, restart bool, skipped string, err error) {
	exe, err := executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Relayouter.exe") {
		return nil, false, "", err
	}
	return startup(exe, current)
}

func startup(exe, current string) (*Previous, bool, string, error) {
	p := &Previous{dir: filepath.Join(filepath.Dir(exe), ".relayouter-previous")}
	data, err := os.ReadFile(filepath.Join(p.dir, "release.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, "", nil
	}
	if err != nil || json.Unmarshal(data, p) != nil || p.From == "" || p.To == "" || p.From == p.To {
		return nil, false, "", errors.New("升级恢复记录异常，请检查 .relayouter-previous")
	}
	if current == p.From {
		// Interrupted download or completed rollback. Never remove an
		// unrelated directory or an unknown executable on ordinary starts.
		_, err := os.Stat(p.program())
		p.remove()
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, p.To, nil
		}
		return nil, false, "", nil
	}
	if current != p.To {
		return nil, false, "", errors.New("旧版记录与程序版本不匹配，请检查 .relayouter-previous")
	}
	started, err := os.OpenFile(filepath.Join(p.dir, "started"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		if err := p.restore(exe); err != nil {
			return nil, false, "", errors.New("旧版程序恢复失败，请检查 .relayouter-previous")
		}
		return nil, true, "", nil
	}
	if err != nil {
		return nil, false, "", errors.New("升级启动记录写入失败")
	}
	return p, false, "", started.Close()
}

func (p *Previous) Confirm() {
	if p != nil {
		p.remove()
	}
}
