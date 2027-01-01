package perchline_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// webhookSig returns the hex HMAC-SHA256 of body under secret, matching the
// signature the webhook handler expects in the X-ATC-Signature header.
func webhookSig(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// operatorWithSchedule builds an API operator map with the given schedule.
func operatorWithSchedule(id string, schedule map[string]any) map[string]any {
	return map[string]any{
		"id":          id,
		"name":        id,
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"schedule":    schedule,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
}

// TestSchedulerIntervalFires verifies an interval-scheduled operator fires on its
// own and produces a scheduled run that executes to completion.
func TestSchedulerIntervalFires(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operatorWithSchedule("tick", map[string]any{"interval": "500ms"})); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}

	// Poll until a scheduled run appears.
	deadline := time.Now().Add(15 * time.Second)
	var runID string
	for {
		status, body := doJSON(t, ts, http.MethodGet, "/v2/operators/tick/runs", nil)
		if status != http.StatusOK {
			t.Fatalf("list runs status = %d (%s)", status, body)
		}
		var runs []*perchline.Run
		if err := json.Unmarshal(body, &runs); err != nil {
			t.Fatal(err)
		}
		for _, r := range runs {
			if r.Trigger == "schedule" {
				runID = r.ID
				break
			}
		}
		if runID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no scheduled run appeared")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Wait for that run to complete successfully.
	for {
		status, body := doJSON(t, ts, http.MethodGet, "/v2/runs/"+runID, nil)
		if status != http.StatusOK {
			t.Fatalf("get run status = %d (%s)", status, body)
		}
		var r perchline.Run
		if err := json.Unmarshal(body, &r); err != nil {
			t.Fatal(err)
		}
		switch r.Status {
		case perchline.StatusOK:
			return
		case perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			t.Fatalf("run errored: %s", r.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSchedulerCronFires is the acceptance test from the spec: an operator with
// schedule.cron: * * * * * fires within the next minute.
func TestSchedulerCronFires(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operatorWithSchedule("cron", map[string]any{"cron": "* * * * *"})); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}

	deadline := time.Now().Add(65 * time.Second)
	var runID string
	for {
		status, body := doJSON(t, ts, http.MethodGet, "/v2/operators/cron/runs", nil)
		if status != http.StatusOK {
			t.Fatalf("list runs status = %d (%s)", status, body)
		}
		var runs []*perchline.Run
		if err := json.Unmarshal(body, &runs); err != nil {
			t.Fatal(err)
		}
		for _, r := range runs {
			if r.Trigger == "schedule" {
				runID = r.ID
				break
			}
		}
		if runID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cron operator did not fire within 65s")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestWebhookTriggersRun verifies a correctly-signed webhook triggers a run
// with trigger "webhook" that executes to completion.
func TestWebhookTriggersRun(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	operator := map[string]any{
		"id":             "wh",
		"name":           "wh",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": "topsecret",
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}

	body := []byte(`{"input":"hello"}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/webhooks/wh", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-ATC-Signature", webhookSig("topsecret", body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("webhook status = %d (%s)", resp.StatusCode, data)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(data, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.RunID == "" {
		t.Fatalf("webhook body = %s", data)
	}

	deadline := time.Now().Add(15 * time.Second)
	for {
		status, rb := doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if status != http.StatusOK {
			t.Fatalf("get run status = %d (%s)", status, rb)
		}
		var r perchline.Run
		if err := json.Unmarshal(rb, &r); err != nil {
			t.Fatal(err)
		}
		switch r.Status {
		case perchline.StatusOK:
			if r.Trigger != "webhook" {
				t.Fatalf("run trigger = %q, want webhook", r.Trigger)
			}
			return
		case perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			t.Fatalf("run errored: %s", r.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not complete", inv.RunID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestWebhookBadSignature verifies a wrong signature is rejected with 401.
func TestWebhookBadSignature(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
		"id":             "wh",
		"name":           "wh",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": "topsecret",
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d", status)
	}

	body := []byte(`{"input":"hi"}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/webhooks/wh", bytes.NewReader(body))
	req.Header.Set("X-ATC-Signature", "deadbeef")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("webhook status = %d, want 401", resp.StatusCode)
	}
}

// TestWebhookMissingSecret verifies an operator without a secret rejects the
// webhook even when a signature is supplied (401).
func TestWebhookMissingSecret(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
		"id":          "wh",
		"name":        "wh",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d", status)
	}

	body := []byte(`{"input":"hi"}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/webhooks/wh", bytes.NewReader(body))
	req.Header.Set("X-ATC-Signature", "whatever")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("webhook status = %d, want 401", resp.StatusCode)
	}
}

// doSignedWebhook posts to the webhook route with an explicit X-ATC-Signature
// header and returns the status code and raw body. An empty sig omits the
// header entirely.
func doSignedWebhook(t *testing.T, ts *httptest.Server, id, sig string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/webhooks/"+id, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if sig != "" {
		req.Header.Set("X-ATC-Signature", sig)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

// errorEnvelope is the {"error": {...}} rejection shape shared by every route.
type errorEnvelope struct {
	Error struct {
		Type       string  `json:"type"`
		Message    string  `json:"message"`
		OperatorID *string `json:"operator_id"`
	} `json:"error"`
}

func decodeErrorEnvelope(t *testing.T, body []byte) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("parse error envelope %q: %v", body, err)
	}
	return env
}

// TestWebhookRejectionIsNotAnExistenceOracle pins the contract that the webhook
// route answers every failure the same way: an id that does not exist, an id
// that is soft-deleted, and an existing id with a missing or wrong signature all
// return 401 with the same type and message. The status code and the envelope
// must not depend on the result of the operator lookup, which would otherwise
// let a caller walk ids and sort "exists" from "does not exist".
func TestWebhookRejectionIsNotAnExistenceOracle(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
		"id":             "wh",
		"name":           "wh",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": "topsecret",
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}

	// The reference rejection: an existing operator with a wrong signature.
	refStatus, refBody := doSignedWebhook(t, ts, "wh", "deadbeef", []byte(`{"input":"hi"}`))
	if refStatus != http.StatusUnauthorized {
		t.Fatalf("existing id, bad signature: status = %d, want 401 (%s)", refStatus, refBody)
	}
	ref := decodeErrorEnvelope(t, refBody)
	if ref.Error.Type != "invalid_signature" {
		t.Fatalf("existing id, bad signature: type = %q, want invalid_signature", ref.Error.Type)
	}
	if ref.Error.OperatorID != nil {
		t.Fatalf("existing id, bad signature: envelope carries operator_id; the field must be omitted")
	}

	cases := []struct {
		name string
		id   string
		sig  string
	}{
		{name: "unknown id, bad signature", id: "nosuchop", sig: "deadbeef"},
		{name: "unknown id, no header", id: "nosuchop", sig: ""},
		{name: "unknown id, signature from another secret", id: "nosuchop", sig: webhookSig("other", []byte(`{"input":"hi"}`))},
		{name: "existing id, no header", id: "wh", sig: ""},
		{name: "existing id, no secret on the operator", id: "wh", sig: "whatever"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := doSignedWebhook(t, ts, tc.id, tc.sig, []byte(`{"input":"hi"}`))
			if status != refStatus {
				t.Fatalf("status = %d, want %d (%s)", status, refStatus, body)
			}
			got := decodeErrorEnvelope(t, body)
			if got.Error.Type != ref.Error.Type || got.Error.Message != ref.Error.Message {
				t.Fatalf("envelope type/message = %q/%q, want %q/%q", got.Error.Type, got.Error.Message, ref.Error.Type, ref.Error.Message)
			}
			// The id under test must not be echoed back: the old 404 envelope did.
			if got.Error.OperatorID != nil {
				t.Fatalf("envelope carries operator_id = %q; the field must be omitted", *got.Error.OperatorID)
			}
		})
	}
}

// TestWebhookSoftDeletedIsNotAnExistenceOracle verifies a soft-deleted operator
// is rejected the same way an unknown id is, with or without a signature.
func TestWebhookSoftDeletedIsNotAnExistenceOracle(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
		"id":             "wh",
		"name":           "wh",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": "topsecret",
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}
	if status, body := doJSON(t, ts, http.MethodDelete, "/v2/operators/wh", nil); status != http.StatusNoContent {
		t.Fatalf("delete operator status = %d, want 204 (%s)", status, body)
	}

	for _, sig := range []string{"", "deadbeef", webhookSig("topsecret", []byte(`{"input":"hi"}`))} {
		label := "no signature"
		if sig != "" {
			label = "signature " + sig[:8]
		}
		status, body := doSignedWebhook(t, ts, "wh", sig, []byte(`{"input":"hi"}`))
		if status != http.StatusUnauthorized {
			t.Fatalf("soft-deleted id (%s): status = %d, want 401 (%s)", label, status, body)
		}
		got := decodeErrorEnvelope(t, body)
		if got.Error.Type != "invalid_signature" || got.Error.Message != "invalid signature" {
			t.Fatalf("soft-deleted id (%s): envelope = %q/%q, want the generic invalid_signature rejection", label, got.Error.Type, got.Error.Message)
		}
		if got.Error.OperatorID != nil {
			t.Fatalf("soft-deleted id (%s): envelope carries operator_id; the field must be omitted", label)
		}
	}
}

// TestOperatorRoutesStillReturn404ForUnknownID verifies the fix is scoped to the
// webhook route: operator CRUD, list, invoke, and delegate keep their documented
// 404 for an id that does not exist.
func TestOperatorRoutesStillReturn404ForUnknownID(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	cases := []struct{ method, path string }{
		{http.MethodGet, "/v2/operators/nosuchop"},
		{http.MethodPut, "/v2/operators/nosuchop"},
		{http.MethodDelete, "/v2/operators/nosuchop"},
		{http.MethodPost, "/v2/operators/nosuchop/invoke"},
		{http.MethodPost, "/v2/operators/nosuchop/delegate"},
	}
	for _, c := range cases {
		var in any
		if c.method != http.MethodGet && c.method != http.MethodDelete {
			in = map[string]any{"input": "hi"}
		}
		status, b := doJSON(t, ts, c.method, c.path, in)
		if status != http.StatusNotFound {
			t.Fatalf("%s %s: status = %d, want 404 (%s)", c.method, c.path, status, b)
		}
		got := decodeErrorEnvelope(t, b)
		if got.Error.Type != "operator_not_found" || got.Error.OperatorID == nil {
			t.Fatalf("%s %s: envelope = %q/%q, want the operator_not_found envelope", c.method, c.path, got.Error.Type, got.Error.Message)
		}
	}

	// The list route is unchanged too: an id that does not exist simply never
	// appears in the listing.
	status, b := doJSON(t, ts, http.MethodGet, "/v2/operators", nil)
	if status != http.StatusOK {
		t.Fatalf("list operators status = %d, want 200 (%s)", status, b)
	}
}

// TestWebhookValidSignatureStillTriggersRun keeps the authenticated path pinned:
// an existing, non-deleted operator with a valid HMAC signature still returns
// 202 with a run id (no regression from the uniform rejection above).
func TestWebhookValidSignatureStillTriggersRun(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
		"id":             "wh",
		"name":           "wh",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": "topsecret",
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d (%s)", status, body)
	}

	body := []byte(`{"input":"hello"}`)
	status, resp := doSignedWebhook(t, ts, "wh", webhookSig("topsecret", body), body)
	if status != http.StatusAccepted {
		t.Fatalf("valid signature: status = %d, want 202 (%s)", status, resp)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(resp, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.RunID == "" {
		t.Fatalf("valid signature: body = %s, want a run_id", resp)
	}
}
