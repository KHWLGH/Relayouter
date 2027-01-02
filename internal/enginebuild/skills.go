package main

// Older desktop clients ask the hub for skills even on loopback. Only
// opt in an authenticated Library client. Leave remoteSkillsFor alone:
// it also controls bulk downloads outside the hub.
func localHubSkills(s string) string {
	return replace(s, "return remoteSkillsFor(r)", `if !local(r) {
		return remoteSkillsFor(r)
	}
	who := access.Caller(r.Context())
	if who.KeyID == "" || (who.Library != access.AdminLocal && who.Library != access.AdminAny) ||
		!ownHost(r.Host) || hubFromPage(r) || FromRouter(r.Context()) || r.Header.Get(RouterHeader) != "" {
		return false, ""
	}
	for name := range r.Header {
		if strings.HasPrefix(name, "Sec-Fetch-") {
			return false, ""
		}
	}
	why := skillsHeldWhy(who)
	return why == "", why`)
}

// Keep the engine's automatic check entry point. Manual checks can be
// cancelled, and publish their discoveries only after the desktop checks
// the catalog revision again under its write lock.
func skillChecks(s string) string {
	s = replace(s, `"crypto/sha256"`, `"context"
	"crypto/sha256"`)
	s = replace(s, section(s, "func CheckSkills()", "// those fetched as anyone apart"), `func CheckSkills() ([]SkillCheck, error) {
		return CheckSkillsContext(context.Background(), nil)
	}

	func CheckSkillsContext(ctx context.Context, guard func() (func(), error)) ([]SkillCheck, error) {
		if err := ctx.Err(); err != nil { return nil, err }
		l, err := func() (*Library, error) {
			if guard != nil {
				release, err := guard()
				if err != nil { return nil, err }
				defer release()
			}
			mu.Lock()
			defer mu.Unlock()
			return load()
		}()
		if err != nil { return nil, err }
	`)
	s = replace(s, "f := &fetcher{}", "f := &fetcher{ctx:ctx}")
	s = replace(s, "sem <- struct{}{}", `select {
			case <-ctx.Done(): return
			case sem <- struct{}{}:
			}`)
	s = replace(s, "for _, ref := range refs {", `for _, ref := range refs {
			if ctx.Err() != nil { return }`)
	s = replace(s, "var c SkillCheck", `if ctx.Err() != nil { return }
		var c SkillCheck`)
	s = replace(s, "known   = map[string][2]string{}", `offers = map[string][]NewSkill{}
		looked = map[string]string{}
		known = map[string][2]string{}`)
	s = replace(s, "gitLooked.Store(repoKey(repo, ref), head)", `omu.Lock()
		looked[repoKey(repo, ref)] = head
		omu.Unlock()`)
	s = replace(s, `newFound.Lock()
						newFound.m[repoKey(repo, ref)] = found
						newFound.Unlock()`, `omu.Lock()
		offers[repoKey(repo, ref)] = found
		omu.Unlock()`)
	s = replace(s, "lookInFolders(l)\n\twg.Wait()", `folders := lookInFolders(ctx, l)
		wg.Wait()
		if err := ctx.Err(); err != nil { return nil, err }
		if guard != nil {
			release, err := guard()
			if err != nil { return nil, err }
			defer release()
		}
		if err := ctx.Err(); err != nil { return nil, err }
		newFound.Lock()
		for key, found := range folders { newFound.m[key] = found }
		for key, found := range offers { newFound.m[key] = found }
		for key, head := range looked { gitLooked.Store(key, head) }
		newFound.Unlock()`)
	s = replace(s, "lastCommit(src Source)", "lastCommit(ctx context.Context, src Source)")
	s = replace(s, "lastCommit(src)", "lastCommit(f.context(), src)")
	s = replace(s, "apiGet(u, 8<<20)", "apiGet(ctx, u, 8<<20)")
	s = replace(s, "func apiGet(u string,", "func apiGet(ctx context.Context, u string,")
	return replace(s, `http.NewRequest("GET", u, nil)`, `http.NewRequestWithContext(ctx, "GET", u, nil)`)
}

func skillDiscovery(s string) string {
	s = replace(s, section(s, "// repoTree is", "// listTree is"), "")
	s = replace(s, "func listTree(repo,", "func listTree(ctx context.Context, repo,")
	s = replace(s, "apiGet(githubAPI+", "apiGet(ctx, githubAPI+")
	s = replace(s, "func treeUnder(repo,", "func treeUnder(ctx context.Context, repo,")
	s = replace(s, "listTree(repo, ref, path)", "listTree(ctx, repo, ref, path)")
	s = replace(s, "return repoTree(repo, ref)", `return listTree(ctx, repo, ref, "")`)
	s = replace(s, "treeUnder(repo, ref, base)", "treeUnder(f.context(), repo, ref, base)")
	return replace(s, section(s, "func lookInFolders(l *Library)", "// newSkills is"), `func lookInFolders(ctx context.Context, l *Library) map[string][]NewSkill {
		offers := map[string][]NewSkill{}
		for _, root := range l.folderRoots() {
			if ctx.Err() != nil { break }
			if found, ok := findNewFolder(l, root); ok { offers[folderKey(root)] = found }
		}
		return offers
	}
	`)
}

// A fetcher created for an installation or other operation still uses
// its original background context.
func skillFetcher(s string) string {
	s = replace(s, "type fetcher struct {", `type fetcher struct {
		ctx context.Context`)
	s = replace(s, "type fetched struct {", `func (f *fetcher) context() context.Context {
		if f.ctx != nil { return f.ctx }
		return context.Background()
	}
	type fetched struct {`)
	s = replace(s, `return fetchPart(context.Background(), src, "")`, `return fetchPart(f.context(), src, "")`)
	s = replace(s, "return askPublic(src)", "return askPublic(f.context(), src)")
	s = replace(s, "func askPublic(src Source)", "func askPublic(ctx context.Context, src Source)")
	return replace(s, `http.NewRequest("HEAD", tarballURL`, `http.NewRequestWithContext(ctx, "HEAD", tarballURL`)
}

func skillGit(s string) string {
	s = replace(s, "func gitRemoteHead(src Source)", "func gitRemoteHead(ctx context.Context, src Source)")
	s = replace(s, "context.WithTimeout(context.Background(), gitTimeout)", "context.WithTimeout(ctx, gitTimeout)")
	return replace(s, "gitRemoteHead(src)", "gitRemoteHead(f.context(), src)")
}
