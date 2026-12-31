package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/gitrepo"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
)

type worktreeChange struct {
	path string
	add  bool
}

// Match the project's relative directory in each checkout, including the
// main one when the registered project lives in a linked worktree. Let
// Magpie own the actual writes, cleanup records and Git exclusions.
func worktreeChanges(ctx context.Context, projects []*library.Project) ([]worktreeChange, error) {
	var changes []worktreeChange
	for _, p := range projects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.MainOnly || len(p.Trees) == 0 && len(projectAgents(p)) == 0 {
			continue
		}
		// A UNC probe can wake a stopped WSL distro.
		if !filepath.IsAbs(p.Dir) || len(filepath.VolumeName(p.Dir)) != 2 {
			continue
		}
		root, common, err := gitrepo.Root(p.Dir)
		if err != nil {
			return nil, err
		}
		if root == "" {
			continue
		}
		rel, err := filepath.Rel(root, p.Dir)
		if err != nil {
			return nil, err
		}
		roots, err := checkoutRoots(common)
		if err != nil {
			return nil, err
		}
		known := make(map[string]bool, len(p.Trees))
		for _, tree := range p.Trees {
			known[strings.ToLower(filepath.Clean(tree.Dir))] = true
		}
		for _, top := range roots {
			if sameGitDirectory(top, root) {
				continue
			}
			dir := filepath.Join(top, rel)
			info, err := os.Stat(dir)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !info.IsDir() {
				continue
			}
			key := strings.ToLower(dir)
			if !known[key] {
				changes = append(changes, worktreeChange{path: dir, add: true})
			}
			delete(known, key)
		}
		for _, tree := range p.Trees {
			if known[strings.ToLower(filepath.Clean(tree.Dir))] {
				changes = append(changes, worktreeChange{path: tree.Dir})
			}
		}
	}
	return changes, nil
}

// A project can be opened through a junction while Git records its other
// path. Treating both spellings as checkouts would trigger a sync every tick.
func sameGitDirectory(a, b string) bool {
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

// Read the same gitdir backlinks that Magpie follows. During checkout Git
// can create the backlink before the target's .git file or HEAD is ready.
// Defer a full sync until both ends identify the same repository.
func checkoutRoots(common string) ([]string, error) {
	var roots []string
	if filepath.Base(common) == ".git" {
		roots = append(roots, filepath.Dir(common))
	}
	base := filepath.Join(common, "worktrees")
	entries, err := os.ReadDir(base)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		data, err := os.ReadFile(filepath.Join(dir, "gitdir"))
		if err != nil {
			return nil, err
		}
		path := strings.TrimSpace(string(data))
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if filepath.Base(path) != ".git" || len(filepath.VolumeName(path)) != 2 {
			return nil, errors.New("请核对 Git 工作树路径")
		}
		top := filepath.Dir(path)
		if _, err := os.Stat(top); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		state, repo, err := provider.GitAt(path)
		if err != nil {
			return nil, err
		}
		if state != "yes" || !sameGitDirectory(repo, common) {
			return nil, errors.New("Git 工作树尚未就绪，请检查仓库或稍后重试")
		}
		if !slices.ContainsFunc(roots, func(root string) bool { return strings.EqualFold(root, top) }) {
			roots = append(roots, top)
		}
	}
	return roots, nil
}
