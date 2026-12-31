// Command update prepares the linker flags and signed Windows updates for build.ps1.
package main

import (
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/egoist/mygo/internal/update"
	"golang.org/x/mod/semver"
)

const (
	defaultArch = "amd64"
	executable  = "Relayouter.exe"
	guideName   = "Relayouter-Guide"
)

type config struct {
	version, repository, baseURL string
	arch, guide                  string
	publicKeyFile, keyFile       string
	history, out, changelog      string
}

func main() {
	log.SetFlags(0)
	var c config
	flag.StringVar(&c.version, "version", "", "release version without the v prefix")
	flag.StringVar(&c.arch, "arch", defaultArch, "Windows architecture (amd64 or arm64)")
	flag.StringVar(&c.guide, "guide", "", "optional offline guide directory to package as Relayouter-Guide")
	flag.StringVar(&c.repository, "repository", "", "GitHub owner/repo, tags v<version>")
	flag.StringVar(&c.baseURL, "url", "", "update directory on HTTPS or loopback HTTP")
	flag.StringVar(&c.publicKeyFile, "public-key-file", "", "optional mygo-update.pub to pin the verification key")
	flag.StringVar(&c.keyFile, "key-file", "", "mygo-update.key file (defaults to MYGO_UPDATER_PRIVATE_KEY contents)")
	flag.StringVar(&c.history, "history", "", "local directory of earlier releases, one subdirectory per version")
	flag.StringVar(&c.changelog, "changelog", "", "override the embedded bilingual notes with a file grouped by ## version headings")
	flag.StringVar(&c.out, "out", "", "output root for a new <version> directory")
	flags := flag.Bool("ldflags", false, "print linker flags only (with -out, also preflight signing)")
	verify := flag.String("verify", "", "verify a signed release in -history against an extracted portable directory")
	exe := flag.String("exe", "", "file to package as Relayouter.exe")
	flag.Parse()
	if *verify != "" && !*flags && *exe == "" && c.out == "" && c.history != "" && flag.NArg() == 0 {
		files, err := c.verifyRelease(*verify)
		if err != nil {
			log.Fatal(err)
		}
		for _, name := range files {
			fmt.Println(name)
		}
		return
	}
	if flag.NArg() != 0 || c.arch == "" || *verify != "" || *flags == (*exe != "") || (!*flags && c.out == "") {
		flag.Usage()
		os.Exit(2)
	}
	if err := c.run(*exe); err != nil {
		log.Fatal(err)
	}
}

func (c config) run(exe string) error {
	if !validVersion(c.version) {
		return errors.New("expected a version such as 0.1.0-preview.2 or 0.1.0")
	}
	feed, base, err := c.urls()
	if err != nil {
		return err
	}
	pub, key, err := c.keys()
	if err != nil {
		return err
	}
	if c.out != "" && key == nil {
		return errors.New("signing requires -key-file or MYGO_UPDATER_PRIVATE_KEY")
	}
	bases, err := c.earlierVersions()
	if err != nil {
		return err
	}
	dest := filepath.Join(c.out, c.version)
	if c.out != "" {
		if _, err := os.Lstat(dest); err == nil {
			return fmt.Errorf("update directory already exists: %s", dest)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if exe == "" {
		fmt.Println(linkerFlags(feed, c.repository, pub))
		return nil
	}
	return c.writeRelease(exe, dest, base, key, bases)
}

func validVersion(s string) bool {
	return semver.Canonical("v"+s) == "v"+s
}

var repositoryName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+$")

func (c config) target() string {
	return "windows-" + cmp.Or(c.arch, defaultArch)
}

func (c config) manifestName() string {
	return update.ManifestName(c.target())
}

func (c config) urls() (feed, base string, err error) {
	if _, ok := peMachines[c.target()]; !ok {
		return "", "", fmt.Errorf("unsupported -arch %q: expected amd64 or arm64", c.arch)
	}
	if (c.repository == "") == (c.baseURL == "") {
		return "", "", errors.New("specify exactly one of -repository and -url")
	}
	if c.repository != "" {
		if !repositoryName.MatchString(c.repository) || strings.HasSuffix(c.repository, "/.") || strings.HasSuffix(c.repository, "/..") {
			return "", "", errors.New("expected a GitHub repository in owner/repo form")
		}
		// MyGo's ResolvePrereleaseFeed recognizes this feed and resolves v* tags.
		// The signed payloads themselves always belong to this exact release.
		releases := "https://github.com/" + c.repository + "/releases/"
		return releases + "latest/download/" + c.manifestName(), releases + "download/v" + c.version + "/", nil
	}
	u, err := url.Parse(c.baseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(c.baseURL, "?#") {
		return "", "", errors.New("expected a directory URL without credentials, query or fragment")
	}
	host := u.Hostname()
	loopback := host == "localhost" || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", "", errors.New("updates require HTTPS or loopback HTTP")
	}
	base = strings.TrimRight(u.String(), "/") + "/"
	return base + c.manifestName(), base, nil
}

func (c config) keys() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	var pub ed25519.PublicKey
	if c.publicKeyFile != "" {
		data, err := os.ReadFile(c.publicKeyFile)
		if err != nil {
			return nil, nil, err
		}
		pub, err = update.ParsePublicKey(string(data))
		if err != nil {
			return nil, nil, err
		}
	}
	secret := os.Getenv("MYGO_UPDATER_PRIVATE_KEY")
	if c.keyFile != "" {
		data, err := os.ReadFile(c.keyFile)
		if err != nil {
			return nil, nil, err
		}
		secret = string(data)
	} else if secret == "" && pub != nil {
		return pub, nil, nil
	}
	if secret == "" {
		return nil, nil, errors.New("supply a MyGo public key file or signing key")
	}
	key, err := update.ParsePrivateKey(secret)
	if err != nil {
		return nil, nil, err
	}
	if !key.Equal(ed25519.NewKeyFromSeed(key.Seed())) {
		return nil, nil, errors.New("inconsistent Ed25519 signing key")
	}
	derived := key.Public().(ed25519.PublicKey)
	if pub != nil && !pub.Equal(derived) {
		return nil, nil, errors.New("the signing key does not match the update public key")
	}
	return derived, key, nil
}

func linkerFlags(feed, repository string, pub ed25519.PublicKey) string {
	const app = "github.com/yetone/magpie/relayouter/internal/appupdate."
	return "-X github.com/egoist/mygo.packageUpdateFeed=" + feed +
		" -X github.com/egoist/mygo.packageUpdateKey=" + base64.StdEncoding.EncodeToString(pub) +
		" -X " + app + "Repository=" + repository +
		" -X " + app + "Feed=" + feed
}
