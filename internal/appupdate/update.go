// Package appupdate adapts MyGo's signed updater to Relayouter's Windows builds.
package appupdate

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
	"golang.org/x/mod/semver"
)

// Set together with MyGo's feed and public key by build.ps1.
var Feed, Repository string

// ProjectURL is also available to local builds and self-hosted update feeds.
func ProjectURL() string {
	if Repository != "" {
		return "https://github.com/" + Repository
	}
	return "https://github.com/KHWLGH/Relayouter"
}

func Configure(version string) {
	mygo.App.SetVersion(version)
	// Take the legacy selection once, even before the first manual check.
	// The editor and network path retry and surface any local read error.
	_, _ = LoadProxy()
	if Feed == "" {
		return
	}
	base, _ := http.DefaultTransport.(*http.Transport)
	if base == nil {
		base = &http.Transport{ForceAttemptHTTP2: true}
	}
	transport := base.Clone()
	transport.Proxy = netproxy.Func
	netproxy.TrustEnvRoots(transport)
	mygo.Updater.SetHTTPClient(&http.Client{Transport: netproxy.Dispatch(transport)})
}

func Check(ctx context.Context, preview bool) (*mygo.Update, error) {
	ctx, err := withProxy(ctx)
	if err != nil {
		return nil, err
	}
	mygo.Updater.SetPrereleases(preview)
	up, err := mygo.Updater.Check(ctx)
	switch {
	case errors.Is(err, mygo.ErrUpdatesDisabled):
		return nil, errors.New("无法更新，请检查程序所在目录和上级目录的写入权限")
	case err != nil:
		return nil, errors.New("无法获取更新清单，请确认版本已发布，并检查网络与更新代理")
	case up == nil:
		return nil, nil
	}
	// A self-hosted feed can also publish previews. Apply the user's
	// channel choice even when MyGo reads the same URL for both channels.
	v := "v" + up.Version
	if semver.Canonical(v) != v {
		return nil, errors.New("更新清单中的版本号无效")
	}
	if !preview && semver.Prerelease(v) != "" {
		return nil, nil
	}
	return up, nil
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// Install returns a path to this process's version for later index workers.
// MyGo swaps the files while the old window and gateway are still running.
func Install(ctx context.Context, up *mygo.Update, progress func(int64, int64)) (string, error) {
	ctx, err := withProxy(ctx)
	if err != nil {
		return "", err
	}
	exe, err := executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Relayouter.exe") {
		return "", errors.New("请将程序命名为 Relayouter.exe 后重试")
	}
	if err := checkDirectory(filepath.Dir(exe)); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if _, err := modelbackup.AutoNow("Relayouter " + mygo.App.Version()); err != nil {
		return "", errors.New("升级前快照创建失败，请检查备份设置和目录权限")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	prev, err := keepPrevious(exe, mygo.App.Version(), up.Version)
	if err != nil {
		return "", errors.New("无法保留旧版程序，请检查可用空间和安装目录权限")
	}
	if err := up.Install(ctx, progress); err != nil {
		// Retain the recovery copy if Windows also prevented MyGo from
		// putting the original executable back after a failed file swap.
		if !matchesVersion(exe, prev.From) {
			return prev.program(), errors.New("程序替换失败，请从 .relayouter-previous 恢复旧程序")
		}
		prev.remove()
		return "", errors.New("更新失败，请检查网络、签名和安装目录权限后重试")
	}
	// The signature covers the archive, the release version is in its
	// manifest. Ensure the signed program actually matches the offer.
	if !matchesVersion(exe, up.Version) {
		if err := prev.restore(exe); err != nil {
			return prev.program(), errors.New("安装文件版本异常，自动恢复失败，请从 .relayouter-previous 恢复旧程序")
		}
		prev.remove()
		return "", errors.New("更新包与版本号不匹配，已恢复旧版")
	}
	return prev.program(), nil
}

const guideDir = "Relayouter-Guide"

// MyGo prunes entries listed by the previous release. Only accept our
// managed files, including older releases that shipped just the executable.
func checkDirectory(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, ".mygo-files"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	list := strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	guide, statErr := os.Lstat(filepath.Join(dir, guideDir))
	missing := errors.Is(statErr, os.ErrNotExist)
	switch {
	case list == guideDir+"\nRelayouter.exe" && (missing || statErr == nil && guide.IsDir()):
		return nil
	case missing && (errors.Is(err, os.ErrNotExist) || list == "Relayouter.exe"):
		return nil
	}
	return errors.New("更新记录与本程序不匹配，请将 Relayouter 放入独立目录后重试")
}
