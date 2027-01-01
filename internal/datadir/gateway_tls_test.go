package datadir

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mtls"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestStorageRechecksCertificateState(t *testing.T) {
	source, dest := t.TempDir(), t.TempDir()
	const name = "mtls/clients.json"
	put(t, source, name, `[{"name":"one"}]`)
	p, err := Scan(t.Context(), source)
	if err != nil || len(p.Groups) != 1 || !p.Groups[0].IncludesMTLS {
		t.Fatal("missing client list", err)
	}
	item := p.Groups[0].files[0]
	put(t, source, name, `[{"name":"two"}]`)
	if err := os.Chtimes(filepath.Join(source, name), item.modified, item.modified); err != nil {
		t.Fatal(err)
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenRoot(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if err := copyFile(t.Context(), src, dst, item); !errors.Is(err, errChanged) {
		t.Fatal("a changed client list must invalidate the preview", err)
	}
}

// Exercise Magpie's mixed HTTP/TLS listener and per-request revocation check.
// Only the guard sees a simulated remote address. All traffic stays on loopback.
func TestGatewayTLSProfile(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv(gateway.TLSCertEnv, "")
	t.Setenv(gateway.TLSKeyEnv, "")
	t.Cleanup(func() { selectDir("") })
	source := settings.Dir()
	put(t, source, "settings.json", `{"https":true,"mtls":true}`)
	ca := mtls.Store{Dir: filepath.Join(source, "mtls")}
	client, err := ca.Issue("test-device")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(client.Cert, client.Key)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(client.CA) {
		t.Fatal("missing test CA")
	}
	if supportsProfiles {
		put(t, source, "https/cert.pem", "external certificate")
		put(t, source, "https/key.pem", "external key")
		p, err := Scan(t.Context(), source)
		if err != nil || !p.HTTPSExcluded {
			t.Fatal("missing certificate notice", err)
		}
		if err := state(t).Import(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		if _, err := Start(true); err != nil || settings.Dir() == source {
			t.Fatal("did not activate the imported profile", err)
		}
		if _, err := os.Stat(filepath.Join(settings.Dir(), "https")); !os.IsNotExist(err) {
			t.Fatal("custom certificate crossed profiles", err)
		}
	}
	if !gateway.MTLSOn() || !gateway.HTTPSOn() || gateway.Scheme() != "https" {
		t.Fatal("wrong TLS settings")
	}

	guard := gateway.ClientCertGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/remote" {
			r.RemoteAddr = "192.0.2.1:4444"
		}
		guard.ServeHTTP(w, r)
	}))
	ln, err := gateway.ServeTLS(srv.Listener)
	if err != nil {
		srv.Listener.Close()
		t.Fatal(err)
	}
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	secure := "https" + strings.TrimPrefix(srv.URL, "http")
	newClient := func(pool *x509.CertPool, certs ...tls.Certificate) *http.Client {
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, Certificates: certs}}
		t.Cleanup(tr.CloseIdleConnections)
		return &http.Client{Transport: tr, Timeout: 5 * time.Second}
	}
	check := func(c *http.Client, url string, status int) {
		t.Helper()
		res, err := c.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("%s: got %d, want %d", url, res.StatusCode, status)
		}
	}
	plain := newClient(roots)
	check(plain, srv.URL, http.StatusNoContent)
	check(plain, secure, http.StatusNoContent)
	check(plain, srv.URL+"/remote", http.StatusForbidden)
	check(plain, secure+"/remote", http.StatusForbidden)
	if res, err := newClient(x509.NewCertPool()).Get(secure); err == nil {
		res.Body.Close()
		t.Fatal("untrusted CA accepted")
	} else if !errors.As(err, new(x509.UnknownAuthorityError)) {
		t.Fatal(err)
	}
	paired := newClient(roots, cert)
	check(paired, secure+"/remote", http.StatusNoContent)
	if n, err := gateway.MTLSStore().Revoke(client.Name); err != nil || n != 1 {
		t.Fatal("revoke", n, err)
	}
	check(paired, secure+"/remote", http.StatusForbidden)
	if supportsProfiles {
		if err := ca.Admits(cert.Leaf); err != nil {
			t.Fatal("revocation affected the source profile", err)
		}
	}
}
