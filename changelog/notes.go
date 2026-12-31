// Package changelog embeds the same per-version notes linked by CHANGELOG.md.
package changelog

import (
	"embed"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
)

//go:embed */zh-CN.md */en-US.md
var files embed.FS

type Release struct {
	Version, Title, Chinese, English string
}

// Updates have one Markdown field. Older clients can still read both sections.
const EnglishHeading = "\n\n## English\n\n"

func UpdateNotes(version string) string {
	for _, release := range History() {
		if release.Version == version {
			return release.Chinese + EnglishHeading + release.English
		}
	}
	return ""
}

func History() []Release {
	var history []Release
	dirs, _ := files.ReadDir(".")
	for _, dir := range dirs {
		version := dir.Name()
		if !semver.IsValid("v" + version) {
			continue
		}
		zh, _ := files.ReadFile(version + "/zh-CN.md")
		en, _ := files.ReadFile(version + "/en-US.md")
		title, chinese := splitNote(string(zh))
		_, english := splitNote(string(en))
		history = append(history, Release{version, title, chinese, english})
	}
	slices.SortFunc(history, func(a, b Release) int {
		return semver.Compare("v"+b.Version, "v"+a.Version)
	})
	return history
}

// The first two paragraphs are the version/date and the language links.
func splitNote(markdown string) (title, body string) {
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	header, rest, _ := strings.Cut(markdown, "\n\n")
	_, body, _ = strings.Cut(rest, "\n\n")
	return strings.TrimPrefix(header, "# "), strings.TrimSpace(body)
}
