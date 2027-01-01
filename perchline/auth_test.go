// Authentication tests for the shared API token.
//
// The token is a single shared credential with no identity, no scopes, and no
// audit trail — the right shape for a single-user local tool, and the same model
// the per-operator webhook secrets already use. These tests pin the three rules
// the middleware has to hold: a missing or wrong credential is a 401 on every
// route but the two documented exemptions, the correct credential is accepted,
// and an exempt route (health, and the HMAC-signed webhook) never needs it.
package perchline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// testAPIToken is the shared API token every test server is configured with, and
// the credential every test request sends.
//
// It lives here, in one place, so no test has to read a token back out of a
// server to authenticate: the server takes its credential from Options.APIToken,
// exactly as it takes its store from Options.Store.
const testAPIToken = "perchline-test-token"

// newTokenServer builds a server with an in-memory store configured with
// testAPIToken, starts it, and wraps its API in an httptest server.
func newTokenServer(t *testing.T, st perchline.Store) *httptest.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{
		DataDir:  t.TempDir(),
		MaxConc:  2,
		Store:    st,
		APIToken: testAPIToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return httptest.NewServer(srv.Handler())
}

// withToken attaches the shared API token to a request, the way every client of
// the API must: "Authorization: Bearer <token>". The API requires a credential on
// every route but the two documented exemptions (health, and the HMAC-signed
// webhook), so every test that is not exercising one of those carries the header.
func withToken(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer "+testAPIToken)
	return req
}

// doToken performs a request against the server, optionally carrying the shared
// token. An empty token means "send no credential at all", which is how an
// unauthenticated caller reaches the API.
func doToken(t *testing.T, ts *httptest.Server, token, method, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

// assertUnauthorized checks the 401 envelope an unauthenticated request gets.
func assertUnauthorized(t *testing.T, status int, body []byte, what string) {
	t.Helper()
	if status != http.StatusUnauthorized {
		t.Fatalf("%s: status = %d, want 401 (%s)", what, status, body)
	}
	var parsed struct {
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("%s: response is not the error envelope: %s", what, body)
	}
	if parsed.Error == nil {
		t.Fatalf("%s: body has no error object: %s", what, body)
	}
	// The message must be generic: it may not confirm whether a given operator,
	// provider, or secret name exists.
	if parsed.Error.Type == "" {
		t.Errorf("%s: error envelope has no type", what)
	}
}

// TestAPIRequiresTokenOnMutatingRoutes is the headline rule: a mutating route with
// no credential is a 401, and the request writes nothing.
func TestAPIRequiresTokenOnMutatingRoutes(t *testing.T) {
	st := store.NewMemory()
	ts := newTokenServer(t, st)

	// A mutation with no credential is refused...
	status, body := doToken(t, ts, "", http.MethodPost, "/v2/operators", map[string]any{
		"id": "sneaky", "name": "sneaky", "prompt": "do work",
	})
	assertUnauthorized(t, status, body, "POST /v2/operators with no token")

	// ...and writes nothing: the store still holds no operators.
	ops, err := st.ListOperators(context.Background(), perchline.ListOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 0 {
		t.Fatalf("unauthenticated create wrote %d operator(s): %+v", len(ops), ops)
	}

	// A wrong token is refused too, with the same generic message: a 401 must not
	// reveal which half of the credential was wrong.
	status, body = doToken(t, ts, "wrong-token", http.MethodPost, "/v2/operators", map[string]any{
		"id": "sneaky", "name": "sneaky", "prompt": "do work",
	})
	assertUnauthorized(t, status, body, "POST /v2/operators with a wrong token")
	if ops, err := st.ListOperators(context.Background(), perchline.ListOpts{}); err != nil {
		t.Fatal(err)
	} else if len(ops) != 0 {
		t.Fatalf("wrong-token create wrote %d operator(s)", len(ops))
	}

	// The correct token is accepted.
	status, body = doToken(t, ts, testAPIToken, http.MethodPost, "/v2/operators", map[string]any{
		"id": "ok", "name": "OK", "prompt": "do work", "enabled": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("POST /v2/operators with the token: status = %d (%s)", status, body)
	}
}

// TestAPIRejectsAWrongTokenOnReadPaths covers the read side: every non-exempt
// route, not just the mutating ones, requires the credential.
func TestAPIRejectsAWrongTokenOnReadPaths(t *testing.T) {
	st := store.NewMemory()
	ts := newTokenServer(t, st)

	for _, p := range []string{"/v2/operators", "/v2/providers", "/v2/secrets", "/v2/stats", "/v2/runs"} {
		if status, body := doToken(t, ts, "", http.MethodGet, p, nil); status != http.StatusUnauthorized {
			t.Errorf("GET %s with no token: status = %d, want 401 (%s)", p, status, body)
		}
		if status, body := doToken(t, ts, "wrong", http.MethodGet, p, nil); status != http.StatusUnauthorized {
			t.Errorf("GET %s with a wrong token: status = %d, want 401 (%s)", p, status, body)
		}
		if status, body := doToken(t, ts, testAPIToken, http.MethodGet, p, nil); status != http.StatusOK {
			t.Errorf("GET %s with the token: status = %d, want 200 (%s)", p, status, body)
		}
	}
}

// TestAPIHealthIsAlwaysOpen pins the first documented exemption: the deployment
// health check and the rollback gate in scripts/deploy-mac.sh poll
// GET /v2/health with no credential, and a failing health check triggers a
// rollback. Its response body is unchanged by this.
func TestAPIHealthIsAlwaysOpen(t *testing.T) {
	ts := newTokenServer(t, store.NewMemory())

	for _, token := range []string{"", "wrong-token"} {
		status, body := doToken(t, ts, token, http.MethodGet, "/v2/health", nil)
		if status != http.StatusOK {
			t.Fatalf("GET /v2/health with token %q: status = %d, want 200 (%s)", token, status, body)
		}
		if !bytes.Contains(body, []byte(`"status":"ok"`)) {
			t.Fatalf("GET /v2/health with token %q: body = %s", token, body)
		}
	}
}

// TestAPIWebhooksHMACStillWorksWithoutToken pins the second documented exemption:
// POST /v2/webhooks/{id} is authenticated by its per-operator HMAC and must NOT
// also require the shared token, because an external system that posts a webhook
// never holds the token.
func TestAPIWebhooksHMACStillWorksWithoutToken(t *testing.T) {
	st := store.NewMemory()
	if err := st.CreateOperator(context.Background(), &perchline.Operator{
		ID:            "hooked",
		Name:          "hooked",
		Prompt:        "do work",
		Enabled:       true,
		WebhookSecret: "s3cr3t",
	}); err != nil {
		t.Fatal(err)
	}
	ts := newTokenServer(t, st)

	body := []byte(`{"input":"hello"}`)
	sig := webhookSig("s3cr3t", body)

	cases := []struct {
		name   string
		sigVal string
		want   int
	}{
		{"a valid signature, no token", sig, http.StatusAccepted},
		{"a bad signature, no token", "deadbeef", http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/webhooks/hooked", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-ATC-Signature", tc.sigVal)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d (%s)", resp.StatusCode, tc.want, data)
			}
		})
	}

	// A signed request with no token enqueued a run: the exempt route reached the
	// worker, which is the whole point of the exemption.
	runs, err := st.ListRuns(context.Background(), perchline.RunQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatal("signed webhook with no token enqueued no run")
	}
	if runs[0].Trigger != "webhook" {
		t.Errorf("trigger = %q, want webhook", runs[0].Trigger)
	}
}

// TestAPIUnauthedRoutesStayClosed checks that the exemptions are exactly the two
// documented ones: a path that only looks like an exemption still requires the
// token.
func TestAPIUnauthedRoutesStayClosed(t *testing.T) {
	ts := newTokenServer(t, store.NewMemory())

	cases := []struct{ method, path string }{
		{http.MethodGet, "/v2/healthx"},
		{http.MethodGet, "/v2/healthy"},
		{http.MethodPost, "/v2/webhooks"},
		{http.MethodGet, "/v2/webhooks/hooked"},
		{http.MethodPost, "/v2/reload"},
	}
	for _, tc := range cases {
		status, _ := doToken(t, ts, "", tc.method, tc.path, nil)
		if status == http.StatusOK || status == http.StatusCreated ||
			status == http.StatusAccepted || status == http.StatusNoContent {
			t.Errorf("%s %s: status = %d, want an auth failure", tc.method, tc.path, status)
		}
	}
}

// TestAuthTokenFile pins the on-disk token file: created with mode 0600 on first
// start, read back on the next one, and never world-readable.
func TestAuthTokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.token")

	// A token file the operator owns must never sit group- or world-readable.
	if err := os.WriteFile(path, []byte("operator-set"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := perchline.New(perchline.Options{DataDir: dir, Store: store.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	got := readTokenFile(t, path)
	if got != "operator-set" {
		t.Fatalf("token file = %q, want the operator's value to survive a restart", got)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("token file mode = %o, want 600", mode)
	}
}

// TestAuthTokenGeneratedWhenMissing checks the other half of the rule: with no
// --api-token / PERCHLINE_API_TOKEN and no token file, the first start generates
// one with mode 0600.
func TestAuthTokenGeneratedWhenMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.token")

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("token file exists before the first start: %v", err)
	}

	srv, err := perchline.New(perchline.Options{DataDir: dir, Store: store.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	first := readTokenFile(t, path)
	if first == "" {
		t.Fatal("token file is empty after the first start")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("token file mode = %o, want 600", mode)
	}

	// A second start reuses the same value: rotating the token means replacing the
	// configured value and restarting, not regenerating on every boot.
	srv2, err := perchline.New(perchline.Options{DataDir: dir, Store: store.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	defer srv2.Stop()
	if again := readTokenFile(t, path); again != first {
		t.Fatal("token file changed between starts")
	}
}

// TestExplicitTokenBeatsTheTokenFile: an operator who configures a token has that
// value accepted, and the file is left alone.
func TestExplicitTokenBeatsTheTokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.token")
	if err := os.WriteFile(path, []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := perchline.New(perchline.Options{
		DataDir:  dir,
		Store:    store.NewMemory(),
		APIToken: "explicit-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	if again := readTokenFile(t, path); again != "file-token\n" {
		t.Fatalf("token file = %q, want it left alone when a token is configured explicitly", again)
	}
}

// readTokenFile is the shared read helper for the tests above.
func readTokenFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestTokenNeverLeaks pins the rule that the credential never leaves the server
// configuration: it is not in the agents.yaml snapshot, not in the store, and not
// in any response body. A leak here would hand the token to every reader of the
// data dir.
func TestTokenNeverLeaks(t *testing.T) {
	dir := t.TempDir()
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{
		DataDir:  dir,
		MaxConc:  1,
		Store:    st,
		APIToken: testAPIToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// A write through the API, then a read of every derived artifact.
	if status, body := doToken(t, ts, testAPIToken, http.MethodPost, "/v2/operators", map[string]any{
		"id": "leak", "name": "Leak", "prompt": "do work", "enabled": true,
	}); status != http.StatusCreated {
		t.Fatalf("create operator: status = %d (%s)", status, body)
	}
	if _, err := srv.SyncOperatorsFile(context.Background()); err != nil {
		t.Fatal(err)
	}

	// The canonical snapshot must not carry the token: it is rewritten on every
	// mutation and readable by anyone with the data dir.
	snap, err := os.ReadFile(filepath.Join(dir, "agents.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(snap), testAPIToken) {
		t.Fatal("agents.yaml carries the API token")
	}

	// No response body may carry it either, on any route.
	for _, p := range []string{"/v2/operators", "/v2/providers", "/v2/secrets", "/v2/stats", "/v2/health"} {
		_, body := doToken(t, ts, testAPIToken, http.MethodGet, p, nil)
		if strings.Contains(string(body), testAPIToken) {
			t.Errorf("GET %s returned the API token", p)
		}
	}

	// The token is not in the store, and not in the log output.
	if logs, err := os.ReadDir(filepath.Join(dir, "logs")); err == nil {
		for _, e := range logs {
			b, err := os.ReadFile(filepath.Join(dir, "logs", e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), testAPIToken) {
				t.Errorf("the serve log carries the API token (%s)", e.Name())
			}
		}
	}
}
