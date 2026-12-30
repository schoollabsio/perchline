package perchline_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// TestValidateSchedule covers the schedule validation matrix directly.
func TestValidateSchedule(t *testing.T) {
	cases := []struct {
		name    string
		sched   *perchline.Schedule
		wantErr bool
	}{
		{"nil schedule", nil, false},
		{"empty schedule", &perchline.Schedule{}, false},
		{"both cron and interval", &perchline.Schedule{Cron: "* * * * *", Interval: "5m"}, true},
		{"bad cron", &perchline.Schedule{Cron: "not a cron"}, true},
		{"good cron", &perchline.Schedule{Cron: "0 0 * * *"}, false},
		{"bad interval", &perchline.Schedule{Interval: "not-a-duration"}, true},
		{"zero interval", &perchline.Schedule{Interval: "0s"}, true},
		{"negative interval", &perchline.Schedule{Interval: "-5m"}, true},
		{"good interval", &perchline.Schedule{Interval: "5m"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := perchline.ValidateSchedule(tc.sched)
			if tc.wantErr && err == nil {
				t.Fatalf("expected an error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestScheduleIsEmpty verifies the IsEmpty semantics used to normalize an
// empty schedule object to nil.
func TestScheduleIsEmpty(t *testing.T) {
	var nilSched *perchline.Schedule
	if !nilSched.IsEmpty() {
		t.Fatalf("nil schedule should report IsEmpty() == true")
	}
	if !(&perchline.Schedule{}).IsEmpty() {
		t.Fatalf("empty schedule should report IsEmpty() == true")
	}
	if (&perchline.Schedule{Cron: "* * * * *"}).IsEmpty() {
		t.Fatalf("cron-bearing schedule should not report IsEmpty() == true")
	}
	if (&perchline.Schedule{Interval: "5m"}).IsEmpty() {
		t.Fatalf("interval-bearing schedule should not report IsEmpty() == true")
	}
}

// TestAPIOperatorSchedulePatch pins the schedule half of the PUT contract:
// absent preserves, null clears, {} clears, object sets (validated).
func TestAPIOperatorSchedulePatch(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	// Create (no schedule).
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id":          "sched",
		"name":        "Sched",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{"*"}, "read": []string{}, "write": []string{}, "env": []string{}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d (%s)", status, body)
	}

	// Set a partial schedule body — sets it.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", map[string]any{
		"schedule": map[string]any{"interval": "5m", "input": "digest"},
	})
	if status != http.StatusOK {
		t.Fatalf("set schedule status = %d (%s)", status, body)
	}
	var a perchline.Operator
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule == nil || a.Schedule.Interval != "5m" || a.Schedule.Input != "digest" {
		t.Fatalf("schedule not set as expected: %+v", a.Schedule)
	}

	// An unrelated field must preserve the schedule (hot-patch).
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("partial PUT status = %d, want 200", status)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/sched", nil)
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule == nil || a.Schedule.Interval != "5m" {
		t.Fatalf("schedule lost across an unrelated PUT: %+v", a.Schedule)
	}

	// Explicit null clears the schedule.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", map[string]any{"schedule": nil})
	if status != http.StatusOK {
		t.Fatalf("clear schedule status = %d (%s)", status, body)
	}
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule != nil {
		t.Fatalf("schedule should be cleared after explicit null: %+v", a.Schedule)
	}

	// Empty object also clears.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", map[string]any{"schedule": map[string]any{}})
	if status != http.StatusOK {
		t.Fatalf("empty schedule status = %d (%s)", status, body)
	}
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule != nil {
		t.Fatalf("schedule should be cleared after empty object: %+v", a.Schedule)
	}

	// A full cron schedule sets cleanly.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", map[string]any{
		"schedule": map[string]any{"cron": "0 0 * * *"},
	})
	if status != http.StatusOK {
		t.Fatalf("set cron status = %d (%s)", status, body)
	}
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule == nil || a.Schedule.Cron != "0 0 * * *" {
		t.Fatalf("cron schedule not set: %+v", a.Schedule)
	}

	// Invalid schedule bodies are rejected with 400 and leave the stored value
	// untouched.
	for _, bad := range []map[string]any{
		{"schedule": map[string]any{"cron": "not-a-cron"}},
		{"schedule": map[string]any{"cron": "* * * * *", "interval": "5m"}},
		{"schedule": map[string]any{"interval": "0s"}},
		{"schedule": map[string]any{"interval": "not-a-duration"}},
	} {
		status, _ = doJSON(t, ts, http.MethodPut, "/v2/operators/sched", bad)
		if status != http.StatusBadRequest {
			t.Fatalf("bad schedule %v -> status = %d, want 400", bad, status)
		}
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/sched", nil)
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Schedule == nil || a.Schedule.Cron != "0 0 * * *" {
		t.Fatalf("stored schedule should survive rejected PUTs: %+v", a.Schedule)
	}
}

// TestAPIOperatorScheduleCreateInvalid verifies POST rejects a bad schedule and
// does not create the operator.
func TestAPIOperatorScheduleCreateInvalid(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id":          "bad",
		"name":        "Bad",
		"prompt":      "p",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"enabled":     true,
		"schedule":    map[string]any{"cron": "not-a-cron"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("create status = %d, want 400 (%s)", status, body)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/v2/operators/bad", nil)
	if status != http.StatusNotFound {
		t.Fatalf("operator should not exist after rejected create, status = %d", status)
	}
}
