package resources

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type workHost struct {
	Host
	sheet *core.Sheet
}

func (h *workHost) PromptSheet(s *core.Sheet) { h.sheet = s }

func (h *workHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(context.Background())
	if err != nil {
		h.sheet = &core.Sheet{Issue: err.Error()}
		return
	}
	h.sheet = s
}

func TestArtifactCreationAndCatalog(t *testing.T) {
	testenv.IsolateAccounts(t)
	if got := len(artifactTemplates()); got != len(artifact.ArtifactTypes()) || got < 8 {
		t.Fatalf("missing starter templates: %d", got)
	}
	h := &workHost{}
	d := Library{Host: h, ArtifactTab: "已归档", artFolder: "old"}
	d.newArtifact()
	id, err := h.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.sheet.Success(id)
	if d.artMenu.Selected != id || d.ArtifactTab != "当前作品" || d.artFolder != "" {
		t.Fatal("new artifact hidden by a previous filter")
	}
	a, err := artifact.Get(id)
	if err != nil || a.Title != "新建文档" || a.Latest() == nil {
		t.Fatalf("create: %v", err)
	}
	title, folder, yes := "示例一", "研究", true
	if err := updateArtifact(a, artifact.MetaPatch{Title: &title, Folder: &folder, Pinned: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := updateArtifact(a, artifact.MetaPatch{Archived: &yes}); !errors.Is(err, core.ErrChanged) {
		t.Fatalf("stale edit accepted: %v", err)
	}
	if _, err := artifact.Duplicate(id); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(artifact.Dir(), strings.Repeat("a", 26))
	if err := os.MkdirAll(bad, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "meta.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	art, err := ReadWorks(t.Context())
	if err != nil || len(art.Items) != 2 || art.Items[0].ID != id || art.issue == "" {
		t.Fatalf("expected pinned first and a recoverable error: %+v, %v", art, err)
	}
	d.ArtifactTab = "已置顶"
	if got := d.artifactItems(art); len(got) != 1 || got[0].ID != id {
		t.Fatalf("pinned filter: %v", got)
	}
	d.artFolder = "别处"
	if len(d.artifactItems(art)) != 0 {
		t.Fatal("folder filter ignored")
	}
	d.artFolder = folder
	d.artifactStorage(art.ByID[id])
	if h.sheet.Title != "存储用量" {
		t.Fatalf("storage: %s", h.sheet.Issue)
	}
	if err := updateArtifact(art.ByID[id], artifact.MetaPatch{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	art, err = ReadWorks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d.ArtifactTab = "已归档"
	if got := d.artifactItems(art); len(got) != 1 || got[0].ID != id {
		t.Fatalf("archive filter: %v", got)
	}
}

func TestArtifactShareServiceChoice(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	// The upstream default is disabled under go test. Exercise the same
	// destination as production without ever approving an upload to it.
	t.Setenv("MAGPIE_SHARE_SITE", magpieShareSite)
	a, err := artifact.PublishPage(artifact.Publish{
		Title: "调研表", Page: []byte("<p>Notes</p>"), Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &workHost{}
	d := Library{Host: h}
	d.shareArtifact(a)
	view := editorView(h.sheet)
	if !view.HasText("Magpie 默认服务（https://usemagpie.ai）") || !view.HasText("局域网") {
		t.Fatal("sharing needs a named destination and a LAN option", view.Texts())
	}
	groupTestClick(t, view, "发布最新版本")
	confirmation := h.sheet
	body := strings.Join(editorView(confirmation).Texts(), " ")
	for _, text := range []string{"Magpie 默认服务", magpieShareSite, "调研表", "v1", "附件", "数据库", "持有链接"} {
		if !strings.Contains(body, text) {
			t.Fatal("missing confirmation detail", text, body)
		}
	}
	d.shareArtifact(a)
	groupTestClick(t, editorView(h.sheet), "分享服务器")
	view = editorView(h.sheet)
	if !h.sheet.Back || !strings.Contains(strings.Join(view.Texts(), " "), "MAGPIE_SHARE_SITE 优先") {
		t.Fatal("missing environment override or return path", view.Texts())
	}
	t.Setenv("MAGPIE_SHARE_SITE", "")
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("saved under a changed environment", err)
	}
	d.editShareSite(a)
	const site = "https://share.example.org/team"
	enterEditorText(t, editorView(h.sheet), "自托管地址", site+"/")
	saved, err := h.sheet.Apply(t.Context())
	if err != nil || saved != site || artifact.ShareSite() != site {
		t.Fatal("custom site was not saved", saved, err)
	}
	h.sheet.Success(saved)
	if h.sheet.Title != "分享作品" || !editorView(h.sheet).HasText("自定义分享服务（"+site+"）") {
		t.Fatal("saving must return to the updated sharing sheet")
	}
	if _, err := confirmation.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("old confirmation accepted a different destination", err)
	}
	for _, address := range []string{"https://user:secret@example.org", site + "?key=secret", site + "#secret", "http://example.org", "///"} {
		d.editShareSite(nil)
		enterEditorText(t, editorView(h.sheet), "自托管地址", address)
		if _, err := h.sheet.Apply(t.Context()); err == nil || artifact.ConfiguredShareSite() != site {
			t.Fatal("unsafe base URL was saved")
		}
	}
	d.editShareSite(nil)
	enterEditorText(t, editorView(h.sheet), "自托管地址", " ")
	if reset, err := h.sheet.Apply(t.Context()); err != nil || reset != magpieShareSite || artifact.ConfiguredShareSite() != "" {
		t.Fatal("clearing the custom site did not restore the stated default", reset, err)
	}
	t.Setenv("MAGPIE_SHARE_SITE", site+"?key=private-fixture")
	d.shareArtifact(a)
	view = editorView(h.sheet)
	if view.HasText("发布最新版本") || strings.Contains(strings.Join(view.Texts(), " "), "private-fixture") || !view.HasText("局域网") {
		t.Fatal("unsafe site exposed credentials, allowed an upload or hid LAN sharing")
	}
}

func TestArtifactLegacyShareDestination(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Setenv("MAGPIE_SHARE_SITE", "https://new.example.org")
	a, err := artifact.PublishPage(artifact.Publish{Title: "旧链接", Page: []byte("<p>First</p>")})
	if err != nil {
		t.Fatal(err)
	}
	a, err = artifact.PublishPage(artifact.Publish{ID: a.ID, Page: []byte("<p>Second</p>")})
	if err != nil {
		t.Fatal(err)
	}
	h := &workHost{}
	d := Library{Host: h}
	for _, site := range []string{magpieShareSite, "https://old.example.org/team"} {
		share := fmt.Sprintf(`{"id":"abcdefghijklmnop","url":"%s/a/abcdefghijklmnop","token":"private-owner","version":1}`, site)
		if err := os.WriteFile(filepath.Join(artifact.Dir(), a.ID, "share.json"), []byte(share), 0600); err != nil {
			t.Fatal(err)
		}
		d.shareArtifact(a)
		groupTestClick(t, editorView(h.sheet), "更新分享")
		body := strings.Join(editorView(h.sheet).Texts(), " ")
		if !strings.Contains(body, site) || !strings.Contains(body, "已有访问权限") ||
			strings.Contains(body, "new.example.org") || strings.Contains(body, "private-owner") {
			t.Fatal("update confirmation did not identify the original service safely")
		}
	}
}

func TestArtifactSharingOnLocalSite(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	const shareID = "abcdefghijklmnop"
	const page = "<!doctype html><p>Local preview</p>"
	const route = "/api/shares/" + shareID
	var requests atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == route+"/bundle" && r.Method == http.MethodGet {
			fmt.Fprintf(w, `{"title":"本机导入","files":[{"path":"index.html","contentBase64":%q}]}`, base64.StdEncoding.EncodeToString([]byte(page)))
			return
		}
		if r.URL.Path == "/api/shares" && r.Method == http.MethodPost {
			fmt.Fprintf(w, `{"id":%q,"url":"http://%s/a/%s","token":"fixture-owner","version":1}`, shareID, r.Host, shareID)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture-owner" {
			http.Error(w, "unexpected access", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case route + "/access":
			fmt.Fprint(w, `{"access":"invited","defaultRole":"view"}`)
		case route + "/blobs":
			fmt.Fprint(w, `{"blobs":[]}`)
		case route + "/links":
			fmt.Fprint(w, `{"links":[]}`)
		case route:
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	a, err := artifact.PublishPage(artifact.Publish{Title: "本机分享", Page: []byte(page)})
	if err != nil {
		t.Fatal(err)
	}
	before, err := readPublicShare(a.ID)
	if err != nil || before.address != "" || before.site != site.URL {
		t.Fatal("expected an unpublished work at the local server")
	}
	h := &workHost{}
	d := Library{Host: h, ArtifactTab: "已分享"}
	d.shareArtifact(a)
	groupTestClick(t, editorView(h.sheet), "发布最新版本")
	body := strings.Join(editorView(h.sheet).Texts(), " ")
	if requests.Load() != 0 || !strings.Contains(body, site.URL) || h.sheet.Submit != "确认上传并发布" {
		t.Fatal("online publication must wait for explicit destination confirmation", body)
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	shared, err := readPublicShare(a.ID)
	if err != nil || shared.address != site.URL+"/a/"+shareID || !errors.Is(before.check(a.ID), core.ErrChanged) {
		t.Fatalf("publish or conflict detection failed: %v", err)
	}
	t.Setenv("MAGPIE_SHARE_SITE", "https://other.example.org")
	if err := shared.check(a.ID); err != nil || shared.site != site.URL {
		t.Fatal("new site moved an existing share", err)
	}
	d.shareAccess(a, shared)
	if h.sheet.Title != "访问权限" {
		t.Fatalf("access control: %s", h.sheet.Issue)
	}
	copy, err := artifact.ImportShared(t.Context(), shared.address, "", "")
	if err != nil || copy.ID == a.ID || copy.Title != "本机导入" {
		t.Fatalf("import: %v", err)
	}
	art, err := ReadWorks(t.Context())
	if err != nil || len(d.artifactItems(art)) != 1 || !art.shared[a.ID] || art.shared[copy.ID] {
		t.Fatalf("wrong sharing status: %v", err)
	}
	data, err := json.Marshal(art)
	if err != nil || strings.Contains(string(data), "fixture-owner") {
		t.Fatal("published catalog leaked owner credentials")
	}
	if err := artifact.Unshare(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	if err := before.check(a.ID); err != nil {
		t.Fatalf("failed to revoke share: %v", err)
	}
}
