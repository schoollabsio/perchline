package perchline_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

type testLineView struct {
	perchline.Line
	OperatorIDs  []string `json:"operator_ids"`
	ChildLineIDs []string `json:"child_line_ids"`
}

func decodeTestLine(t *testing.T, body []byte) testLineView {
	t.Helper()
	var view testLineView
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("decode line response %s: %v", body, err)
	}
	return view
}

func TestAPILinesOrganizationalLifecycle(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	status, body := doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{
		"id": "root", "name": "Root", "output": "root output",
	})
	if status != http.StatusCreated {
		t.Fatalf("create root status = %d, want 201 (%s)", status, body)
	}
	root := decodeTestLine(t, body)
	if root.ID != "root" || root.Output != "root output" || root.LeadOperatorID != "" {
		t.Fatalf("created root = %+v", root)
	}
	if root.OperatorIDs == nil || root.ChildLineIDs == nil {
		t.Fatalf("create response missing derived Line arrays: %+v", root)
	}

	status, body = doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{
		"id": "child", "parent_line_id": "root",
	})
	if status != http.StatusCreated {
		t.Fatalf("create child status = %d, want 201 (%s)", status, body)
	}

	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "member", "prompt": "p", "model": "anthropic/claude-sonnet-4-6", "enabled": true, "line_id": "root",
	})
	if status != http.StatusCreated {
		t.Fatalf("create member status = %d, want 201 (%s)", status, body)
	}

	// An omitted line_id preserves membership; an explicit null unassigns it.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/member", map[string]any{"name": "Member"})
	if status != http.StatusOK {
		t.Fatalf("patch member status = %d, want 200 (%s)", status, body)
	}
	var operator perchline.Operator
	if err := json.Unmarshal(body, &operator); err != nil {
		t.Fatal(err)
	}
	if operator.LineID != "root" {
		t.Fatalf("omitted line_id changed membership to %q", operator.LineID)
	}
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/member", map[string]any{"line_id": nil})
	if status != http.StatusOK {
		t.Fatalf("unassign member status = %d, want 200 (%s)", status, body)
	}
	if err := json.Unmarshal(body, &operator); err != nil {
		t.Fatal(err)
	}
	if operator.LineID != "" {
		t.Fatalf("explicit null left membership %q", operator.LineID)
	}
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/member", map[string]any{"line_id": "root"})
	if status != http.StatusOK {
		t.Fatalf("reassign member status = %d, want 200 (%s)", status, body)
	}

	// Hot-patch preserves fields that were not present in the request.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/lines/root", map[string]any{"name": "Renamed"})
	if status != http.StatusOK {
		t.Fatalf("patch line status = %d, want 200 (%s)", status, body)
	}
	root = decodeTestLine(t, body)
	if root.Name != "Renamed" || root.Output != "root output" {
		t.Fatalf("hot patch did not preserve output: %+v", root)
	}

	status, body = doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{"id": "root"})
	if status != http.StatusConflict {
		t.Fatalf("duplicate line status = %d, want 409 (%s)", status, body)
	}
	var envelope struct {
		Error perchline.APIError `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Error.Type != "line_conflict" || envelope.Error.LineID != "root" {
		t.Fatalf("duplicate error = %+v", envelope.Error)
	}

	status, body = doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{"id": "bad", "parent_line_id": "bad"})
	if status != http.StatusBadRequest {
		t.Fatalf("self-parent status = %d, want 400 (%s)", status, body)
	}
	status, body = doJSON(t, ts, http.MethodPut, "/v2/lines/root", map[string]any{"parent_line_id": "child"})
	if status != http.StatusBadRequest {
		t.Fatalf("cycle status = %d, want 400 (%s)", status, body)
	}

	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines/root", nil)
	if status != http.StatusOK {
		t.Fatalf("get root status = %d, want 200 (%s)", status, body)
	}
	root = decodeTestLine(t, body)
	if len(root.OperatorIDs) != 1 || root.OperatorIDs[0] != "member" || len(root.ChildLineIDs) != 1 || root.ChildLineIDs[0] != "child" {
		t.Fatalf("root view membership = %+v", root)
	}

	status, _ = doJSON(t, ts, http.MethodDelete, "/v2/lines/root", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete root status = %d, want 204", status)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines/root", nil)
	if status != http.StatusNotFound {
		t.Fatalf("deleted line get status = %d, want 404 (%s)", status, body)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/member", nil)
	if status != http.StatusOK {
		t.Fatalf("get member after delete status = %d (%s)", status, body)
	}
	if err := json.Unmarshal(body, &operator); err != nil {
		t.Fatal(err)
	}
	if operator.LineID != "" {
		t.Fatalf("member remained in deleted line: %q", operator.LineID)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines/child", nil)
	if status != http.StatusOK {
		t.Fatalf("get promoted child status = %d (%s)", status, body)
	}
	child := decodeTestLine(t, body)
	if child.ParentLineID != nil {
		t.Fatalf("child was not promoted to root's parent: %v", *child.ParentLineID)
	}

	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines", nil)
	if status != http.StatusOK {
		t.Fatalf("list lines status = %d (%s)", status, body)
	}
	var lines []testLineView
	if err := json.Unmarshal(body, &lines); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0].ID != "child" {
		t.Fatalf("active lines after delete = %+v", lines)
	}
}

func TestAPIListLinesEmptyArray(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, body := doJSON(t, ts, http.MethodGet, "/v2/lines", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, body)
	}
	var lines []testLineView
	if err := json.Unmarshal(body, &lines); err != nil {
		t.Fatal(err)
	}
	if lines == nil || len(lines) != 0 {
		t.Fatalf("empty lines response = %#v, want non-nil empty array", lines)
	}
}

func TestAPILineNullablePatch(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "lead", "prompt": "p", "model": "anthropic/claude-sonnet-4-6", "enabled": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create lead status = %d (%s)", status, body)
	}
	for _, line := range []map[string]any{
		{"id": "parent"},
		{"id": "child", "parent_line_id": "parent", "lead_operator_id": "lead", "output": "before", "name": "Child"},
	} {
		status, body = doJSON(t, ts, http.MethodPost, "/v2/lines", line)
		if status != http.StatusCreated {
			t.Fatalf("create line status = %d (%s)", status, body)
		}
	}

	status, body = doJSON(t, ts, http.MethodPut, "/v2/lines/child", map[string]any{
		"output": nil, "lead_operator_id": nil, "parent_line_id": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("clear nullable fields status = %d (%s)", status, body)
	}
	child := decodeTestLine(t, body)
	if child.Output != "" || child.LeadOperatorID != "" || child.ParentLineID != nil || child.Name != "Child" {
		t.Fatalf("nullable patch = %+v", child)
	}

	status, body = doJSON(t, ts, http.MethodPut, "/v2/lines/child", map[string]any{
		"output": "after", "lead_operator_id": "lead", "parent_line_id": "parent",
	})
	if status != http.StatusOK {
		t.Fatalf("restore nullable fields status = %d (%s)", status, body)
	}
	child = decodeTestLine(t, body)
	if child.Output != "after" || child.LeadOperatorID != "lead" || child.ParentLineID == nil || *child.ParentLineID != "parent" {
		t.Fatalf("restored nullable fields = %+v", child)
	}
}

func TestAPILinesRejectUnroutableIDs(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	// The UI enforces the no-slash rule; the API enforces the same rule, so a
	// create can never store an id that cannot be routed back on /v2/lines/{id}.
	status, body := doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{"id": "a/b"})
	if status != http.StatusBadRequest {
		t.Fatalf("create slash id status = %d, want 400 (%s)", status, body)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d (%s)", status, body)
	}
	var lines []testLineView
	if err := json.Unmarshal(body, &lines); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 0 {
		t.Fatalf("rejected create stored a line: %+v", lines)
	}
}

func TestAPICreateLineClearsDeletedMarker(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	// deleted_at is a server-managed marker: a request body must not be able to
	// create a born-deleted row, and the created line must be visible on the
	// next GET.
	status, body := doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{
		"id": "fresh", "deleted_at": "2020-01-02T03:04:05Z",
	})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	created := decodeTestLine(t, body)
	if created.ID != "fresh" || created.Deleted() {
		t.Fatalf("created line = %+v", created)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/lines/fresh", nil)
	if status != http.StatusOK {
		t.Fatalf("get fresh status = %d, want 200 (%s)", status, body)
	}
}

// TestAPIRejectsDotSegmentIDs is the dot-segment counterpart of the
// non-routable id tests: "." and ".." are URL path segments that URL parsing
// resolves before a request is ever sent (/lines/. becomes /lines/, /lines/..
// becomes /), so a row stored under one of those ids could never be reopened
// through its own detail route. The shared id rule rejects both values on both
// resources, on every store, before a single row is written.
func TestAPIRejectsDotSegmentIDs(t *testing.T) {
	for _, id := range []string{".", ".."} {
		t.Run("line id "+id, func(t *testing.T) {
			for _, impl := range configStoreImpls {
				t.Run(impl.name, func(t *testing.T) {
					dir := t.TempDir()
					st := impl.open(t, dir)
					srv, err := perchline.New(perchline.Options{DataDir: dir, MaxConc: 2, Store: st})
					if err != nil {
						t.Fatal(err)
					}
					ts := httptest.NewServer(srv.Handler())
					defer ts.Close()

					status, body := doJSON(t, ts, http.MethodPost, "/v2/lines", map[string]any{"id": id, "name": "Dot"})
					if status != http.StatusBadRequest {
						t.Fatalf("create status = %d, want 400 (%s)", status, body)
					}
					if !strings.Contains(string(body), "line id must not be") {
						t.Fatalf("error body = %s, want the id rule", body)
					}
					// The rejected create stores nothing, so neither the listing nor the
					// detail route can ever return a row under the id.
					assertNoStoredRows(t, st, []string{id})
					status, body = doJSON(t, ts, http.MethodGet, "/v2/lines", nil)
					if status != http.StatusOK {
						t.Fatalf("list status = %d (%s)", status, body)
					}
					var lines []testLineView
					if err := json.Unmarshal(body, &lines); err != nil {
						t.Fatal(err)
					}
					if len(lines) != 0 {
						t.Fatalf("rejected create stored a line: %+v", lines)
					}
				})
			}
		})
		t.Run("operator id "+id, func(t *testing.T) {
			for _, impl := range configStoreImpls {
				t.Run(impl.name, func(t *testing.T) {
					dir := t.TempDir()
					st := impl.open(t, dir)
					srv, err := perchline.New(perchline.Options{DataDir: dir, MaxConc: 2, Store: st})
					if err != nil {
						t.Fatal(err)
					}
					ts := httptest.NewServer(srv.Handler())
					defer ts.Close()

					status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
						"id":          id,
						"name":        "Dot",
						"prompt":      "do work",
						"model":       "anthropic/claude-sonnet-4-6",
						"permissions": map[string]any{},
					})
					if status != http.StatusBadRequest {
						t.Fatalf("create status = %d, want 400 (%s)", status, body)
					}
					if !strings.Contains(string(body), "operator id must not be") {
						t.Fatalf("error body = %s, want the id rule", body)
					}
					assertNoStoredRows(t, st, []string{id})
				})
			}
		})
	}
}

// TestAPIDotSegmentIDsCannotBeAddressedOnDetailRoutes is the get/detail
// counterpart of TestAPIRejectsDotSegmentIDs. A browser cannot send a raw "."
// segment: URL parsing normalizes /lines/. to /lines/ and /lines/.. to /
// before the request is ever sent, so a stored id of "." or ".." could never
// be reopened through the detail route. A raw client can send the literal
// segment on the wire, and the routes must treat those ids consistently with
// the shared rule: GET reports a missing record — no create path can ever
// store a row under a dot-segment id — and the mutation routes reject the id
// rule before any store read. Both resources and both store implementations
// must behave identically.
func TestAPIDotSegmentIDsCannotBeAddressedOnDetailRoutes(t *testing.T) {
	for _, res := range []struct {
		name       string
		collection string
	}{
		{name: "lines", collection: "/v2/lines"},
		{name: "operators", collection: "/v2/operators"},
	} {
		for _, seg := range []string{".", ".."} {
			t.Run(res.name+" "+seg, func(t *testing.T) {
				for _, impl := range configStoreImpls {
					t.Run(impl.name, func(t *testing.T) {
						dir := t.TempDir()
						st := impl.open(t, dir)
						srv, err := perchline.New(perchline.Options{DataDir: dir, MaxConc: 2, Store: st})
						if err != nil {
							t.Fatal(err)
						}
						ts := httptest.NewServer(srv.Handler())
						defer ts.Close()

						// The get route looks the id up as-is: a dot-segment id is a
						// missing record, and no create path can store one.
						status, body := doJSON(t, ts, http.MethodGet, res.collection+"/"+seg, nil)
						if status != http.StatusNotFound {
							t.Fatalf("get status = %d, want 404 (%s)", status, body)
						}

						// The mutation routes reject the id rule before any store read,
						// so neither a patch nor a delete can touch a row under the id.
						status, body = doJSON(t, ts, http.MethodPut, res.collection+"/"+seg, map[string]any{"name": "Renamed"})
						if status != http.StatusBadRequest {
							t.Fatalf("put status = %d, want 400 (%s)", status, body)
						}
						if !strings.Contains(string(body), "must not be") {
							t.Fatalf("error body = %s, want the id rule", body)
						}
						status, body = doJSON(t, ts, http.MethodDelete, res.collection+"/"+seg, nil)
						if status != http.StatusBadRequest {
							t.Fatalf("delete status = %d, want 400 (%s)", status, body)
						}
						if !strings.Contains(string(body), "must not be") {
							t.Fatalf("error body = %s, want the id rule", body)
						}

						// No route stored a row under either dot-segment id.
						assertNoStoredRows(t, st, []string{".", ".."})
					})
				}
			})
		}
	}
}
