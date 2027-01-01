package perchline_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// newUIServer builds a server with an in-memory store (no workers needed —
// the UI layer never touches the queue).
func newUIServer(t *testing.T, dev bool) *httptest.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{
		APIToken: testAPIToken,
		DataDir:  t.TempDir(),
		MaxConc:  1,
		Store:    store.NewMemory(),
		Dev:      dev,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return httptest.NewServer(srv.Handler())
}

func getRaw(t *testing.T, ts *httptest.Server, path string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data), resp.Header
}

func TestSPAIndexServedAtRoot(t *testing.T) {
	ts := newUIServer(t, false)
	status, body, hdr := getRaw(t, ts, "/")
	if status != http.StatusOK {
		t.Fatalf("root status = %d, want 200", status)
	}
	if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("content-type = %q, want text/html", ct)
	}
	if !strings.Contains(body, "<html") {
		t.Fatalf("root body does not look like HTML: %.80s", body)
	}
	if cc := hdr.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("cache-control = %q, want no-cache", cc)
	}
}

func TestComponentsRouteDevOnly(t *testing.T) {
	prod := newUIServer(t, false)
	if status, _, _ := getRaw(t, prod, "/components"); status != http.StatusNotFound {
		t.Fatalf("prod /components status = %d, want 404", status)
	}
	if status, _, _ := getRaw(t, prod, "/components/tokens"); status != http.StatusNotFound {
		t.Fatalf("prod /components/tokens status = %d, want 404", status)
	}

	dev := newUIServer(t, true)
	status, body, hdr := getRaw(t, dev, "/components")
	if status != http.StatusOK {
		t.Fatalf("dev /components status = %d, want 200", status)
	}
	if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("dev /components content-type = %q, want text/html", ct)
	}
	if !strings.Contains(body, "<html") {
		t.Fatalf("dev /components body does not look like HTML")
	}
	if status, _, _ := getRaw(t, dev, "/components/tokens"); status != http.StatusOK {
		t.Fatalf("dev /components/tokens status = %d, want 200", status)
	}
}

func TestSPAFallbackServesIndexForUnknownPaths(t *testing.T) {
	ts := newUIServer(t, false)
	status, body, _ := getRaw(t, ts, "/some/deep/path")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (SPA fallback)", status)
	}
	if !strings.Contains(body, "<html") {
		t.Fatalf("fallback body does not look like HTML: %.80s", body)
	}
}

func TestAPI404StaysPlainText(t *testing.T) {
	ts := newUIServer(t, false)
	status, body, _ := getRaw(t, ts, "/v2/nope")
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
	if strings.Contains(body, "<html") {
		t.Fatalf("API 404 must not serve the SPA: %.80s", body)
	}
}

func TestAssetsMissingInCommittedPlaceholder(t *testing.T) {
	ts := newUIServer(t, false)
	if status, _, _ := getRaw(t, ts, "/assets/index-nope.js"); status != http.StatusNotFound {
		t.Fatalf("missing asset status = %d, want 404", status)
	}
}
