package perchline_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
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
		"permissions": map[string]any{"net": []string{"*"}, "read": []string{}, "write": []string{}, "env": []string{}},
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
		"permissions":    map[string]any{"net": []string{"*"}, "read": []string{}, "write": []string{}, "env": []string{}},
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
		"permissions":    map[string]any{"net": []string{"*"}, "read": []string{}, "write": []string{}, "env": []string{}},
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
		"permissions": map[string]any{"net": []string{"*"}, "read": []string{}, "write": []string{}, "env": []string{}},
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
