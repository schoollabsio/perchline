package store_test

// Store conformance suite: both implementations of the perchline.Store
// interface must return the same typed sentinel errors under the same
// conditions, so no caller can depend on which store is injected.
//
// The typed sentinels (ErrOperatorNotFound, ErrOperatorConflict,
// ErrRunNotFound, ...) are the contract the HTTP layer codes against
// (writeAPIError / NewAPIError map them to status codes), so an ad-hoc
// error string or a raw driver error crossing the Store boundary is a
// bug this suite fails.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// storeImpl pairs a store constructor with the scenario the suite runs.
type storeImpl struct {
	name string
	// open returns a fresh store and a cleanup func.
	open func(t *testing.T) (perchline.Store, func())
}

// conformanceStores returns one entry per Store implementation the suite
// must cover. Adding a new implementation means adding an entry here — the
// scenarios then run against it automatically, so the two (or three) stores
// can never drift apart silently.
func conformanceStores(t *testing.T) []storeImpl {
	t.Helper()
	return []storeImpl{
		{
			name: "memory",
			open: func(t *testing.T) (perchline.Store, func()) {
				return store.NewMemory(), func() {}
			},
		},
		{
			name: "sqlite",
			open: func(t *testing.T) (perchline.Store, func()) {
				path := filepath.Join(t.TempDir(), "test.db")
				st, err := store.OpenSQLite(path)
				if err != nil {
					t.Fatalf("open sqlite: %v", err)
				}
				return st, func() { _ = st.Close() }
			},
		},
	}
}

// newTestOperator returns a minimal enabled operator with the given id.
func newTestOperator(id string) *perchline.Operator {
	return &perchline.Operator{
		ID:      id,
		Name:    "Op " + id,
		Prompt:  "p",
		Model:   "anthropic/claude-sonnet-4-6",
		Enabled: true,
		Source:  perchline.SourceAPI,
	}
}

// TestStoreConformanceDuplicateOperatorCreate: a duplicate CreateOperator
// must return the typed ErrOperatorConflict sentinel (matched via
// errors.Is), never a raw driver error, and must leave the existing record
// untouched.
func TestStoreConformanceDuplicateOperatorCreate(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			a := newTestOperator("dupe")
			if err := st.CreateOperator(ctx, a); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			err := st.CreateOperator(ctx, newTestOperator("dupe"))
			if err == nil {
				t.Fatal("duplicate create returned nil, want ErrOperatorConflict")
			}
			if !errors.Is(err, perchline.ErrOperatorConflict) {
				t.Fatalf("duplicate create error %v (%T) does not match ErrOperatorConflict", err, err)
			}
			// The existing record is unchanged by the failed create.
			got, err := st.GetOperator(ctx, "dupe")
			if err != nil {
				t.Fatalf("get operator: %v", err)
			}
			if got.ID != "dupe" {
				t.Fatalf("operator id = %q, want dupe", got.ID)
			}
		})
	}
}

// TestStoreConformanceUpdateOperatorMissingID: an update on a missing id
// must return ErrOperatorNotFound and must not create the row.
func TestStoreConformanceUpdateOperatorMissingID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.UpdateOperator(ctx, newTestOperator("ghost"))
			if err == nil {
				t.Fatal("update on missing id returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("update error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			// No row may have been materialized by the failed update.
			if _, err := st.GetOperator(ctx, "ghost"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("get after failed update: %v, want ErrOperatorNotFound", err)
			}
		})
	}
}

// TestStoreConformanceDuplicateRunInsert: a duplicate InsertRun must return
// the typed ErrRunConflict sentinel (matched via errors.Is), never a raw
// driver error and never a silent overwrite, and must leave the existing run
// (and its listing position) untouched.
func TestStoreConformanceDuplicateRunInsert(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			first := &perchline.Run{ID: "r-dupe", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "first"}
			if err := st.InsertRun(ctx, first); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			err := st.InsertRun(ctx, &perchline.Run{ID: "r-dupe", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "second"})
			if err == nil {
				t.Fatal("duplicate insert returned nil, want ErrRunConflict")
			}
			if !errors.Is(err, perchline.ErrRunConflict) {
				t.Fatalf("duplicate insert error %v (%T) does not match ErrRunConflict", err, err)
			}

			// The existing record is unchanged by the failed insert.
			got, err := st.GetRun(ctx, "r-dupe")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.Output != "first" {
				t.Fatalf("run output = %q, want first (the duplicate must not overwrite)", got.Output)
			}

			// The run appears exactly once in listings: a rejected duplicate
			// never adds a second entry for the same id.
			runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "owner"})
			if err != nil {
				t.Fatalf("list runs: %v", err)
			}
			seen := 0
			for _, r := range runs {
				if r.ID == "r-dupe" {
					seen++
				}
			}
			if seen != 1 {
				t.Fatalf("ListRuns returned %d entries for r-dupe, want 1", seen)
			}
		})
	}
}

// assertTypedSentinel fails the test unless err matches one of the typed
// sentinels declared in errors.go. A bare driver error crossing the Store
// boundary is the bug this suite exists to catch: it would surface as an HTTP
// 500 carrying an internal message instead of a typed envelope.
func assertTypedSentinel(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a typed sentinel error, got nil")
	}
	typed := []error{
		perchline.ErrOperatorNotFound,
		perchline.ErrOperatorConflict,
		perchline.ErrProviderNotFound,
		perchline.ErrProviderConflict,
		perchline.ErrProviderInUse,
		perchline.ErrRunNotFound,
		perchline.ErrRunConflict,
	}
	for _, s := range typed {
		if errors.Is(err, s) {
			return
		}
	}
	t.Fatalf("error %v does not match any typed sentinel (a raw driver error leaked across the Store boundary)", err)
}

// TestStoreConformanceInsertRunMissingOperator: a run cannot point at an
// operator that does not exist. Both stores must return the typed
// ErrOperatorNotFound sentinel — never a raw FOREIGN KEY driver error, and
// never a silently accepted orphan run — and must leave no run behind.
func TestStoreConformanceInsertRunMissingOperator(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.InsertRun(ctx, &perchline.Run{ID: "r-orphan", OperatorID: "ghost-operator", Trigger: "http", Status: perchline.StatusRunning})
			if err == nil {
				t.Fatal("InsertRun under a missing operator returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("InsertRun error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			assertTypedSentinel(t, err)

			// The rejected insert materializes nothing: the run is not readable
			// and does not appear in any listing.
			if _, err := st.GetRun(ctx, "r-orphan"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("get run after a rejected insert: %v, want ErrRunNotFound", err)
			}
			runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "ghost-operator"})
			if err != nil {
				t.Fatalf("list runs: %v", err)
			}
			if len(runs) != 0 {
				t.Fatalf("ListRuns returned %d runs for a missing operator, want 0", len(runs))
			}
		})
	}
}

// TestStoreConformanceUpdateRunMissingOperator: re-pointing a run at an
// operator that does not exist returns the typed ErrOperatorNotFound on both
// stores, and the stored run is left untouched.
func TestStoreConformanceUpdateRunMissingOperator(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			r := &perchline.Run{ID: "r-live", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "first"}
			if err := st.InsertRun(ctx, r); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// Re-point the run at an operator that does not exist.
			r.OperatorID = "ghost-operator"
			err := st.UpdateRun(ctx, r)
			if err == nil {
				t.Fatal("UpdateRun under a missing operator returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("UpdateRun error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			assertTypedSentinel(t, err)

			// The rejected update changed nothing: the run still belongs to its
			// original operator and keeps its recorded output.
			got, err := st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.OperatorID != "owner" {
				t.Fatalf("run operator = %q, want owner (the rejected update must not re-point it)", got.OperatorID)
			}
			if got.Output != "first" {
				t.Fatalf("run output = %q, want first", got.Output)
			}
		})
	}
}

// TestStoreConformanceMissingOperatorVersusMissingRun: the two stores must
// answer the same way for the same missing id, whichever domain it belongs
// to. A run under a missing operator is ErrOperatorNotFound; an event under a
// missing run is ErrRunNotFound; neither is a raw driver error.
func TestStoreConformanceMissingOperatorVersusMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			if err := st.InsertRun(ctx, &perchline.Run{ID: "r-ok", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning}); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// A missing operator id is reported as ErrOperatorNotFound ...
			if err := st.InsertRun(ctx, &perchline.Run{ID: "r-x", OperatorID: "ghost"}); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("InsertRun under a missing operator: %v, want ErrOperatorNotFound", err)
			}
			// ... while a missing run id is reported as ErrRunNotFound, and the
			// two are never confused for one another.
			if err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "ghost-run"}); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("AppendEvent under a missing run: %v, want ErrRunNotFound", err)
			}
			if err := st.SetContainerID(ctx, "ghost-run", "c"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID under a missing run: %v, want ErrRunNotFound", err)
			}

			// An event under the run that does exist is accepted, and the run's
			// own id is never mistaken for an operator id.
			if err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "r-ok", Type: perchline.EventText, Data: "{}"}); err != nil {
				t.Fatalf("append event: %v", err)
			}
			events, err := st.ListEvents(ctx, "r-ok", 0)
			if err != nil {
				t.Fatalf("list events: %v", err)
			}
			if len(events) != 1 {
				t.Fatalf("ListEvents returned %d events, want 1", len(events))
			}
		})
	}
}

// TestStoreConformanceProviderDomain pins the provider-domain half of the
// documented contract on both stores: a lookup or mutate on an id that does
// not exist returns the typed ErrProviderNotFound sentinel, a duplicate create
// returns the typed ErrProviderConflict sentinel (matched via errors.Is, never
// a raw driver error), and the listing method is a query that never reports a
// missing id.
func TestStoreConformanceProviderDomain(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			// A missing provider name is the typed not-found sentinel.
			if _, err := st.GetProvider(ctx, "ghost"); !errors.Is(err, perchline.ErrProviderNotFound) {
				t.Fatalf("GetProvider on missing name: %v, want ErrProviderNotFound", err)
			}

			// Create is never an upsert: a duplicate name is the typed conflict
			// sentinel, and the rejected create leaves the existing entry intact.
			p := perchline.CustomProvider{BaseURL: "https://first.example", API: "openai"}
			if err := st.CreateProvider(ctx, "shared", p); err != nil {
				t.Fatalf("create provider: %v", err)
			}
			err := st.CreateProvider(ctx, "shared", perchline.CustomProvider{BaseURL: "https://second.example", API: "openai"})
			if err == nil {
				t.Fatal("duplicate create returned nil, want ErrProviderConflict")
			}
			if !errors.Is(err, perchline.ErrProviderConflict) {
				t.Fatalf("duplicate create error %v (%T) does not match ErrProviderConflict", err, err)
			}
			got, err := st.GetProvider(ctx, "shared")
			if err != nil {
				t.Fatalf("get provider: %v", err)
			}
			if got.BaseURL != "https://first.example" {
				t.Fatalf("provider base_url = %q, want the original (the duplicate must not overwrite it)", got.BaseURL)
			}

			// Update and Delete on a missing name are the typed not-found
			// sentinel, never a silent no-op.
			if err := st.UpdateProvider(ctx, "ghost", p); !errors.Is(err, perchline.ErrProviderNotFound) {
				t.Fatalf("UpdateProvider on missing name: %v, want ErrProviderNotFound", err)
			}
			if err := st.DeleteProvider(ctx, "ghost"); !errors.Is(err, perchline.ErrProviderNotFound) {
				t.Fatalf("DeleteProvider on missing name: %v, want ErrProviderNotFound", err)
			}

			// An update on an existing name applies; a delete on the existing
			// name succeeds and the name is gone (a second delete is then a
			// typed not-found).
			p.BaseURL = "https://updated.example"
			if err := st.UpdateProvider(ctx, "shared", p); err != nil {
				t.Fatalf("update provider: %v", err)
			}
			if got, err = st.GetProvider(ctx, "shared"); err != nil || got.BaseURL != "https://updated.example" {
				t.Fatalf("update did not apply: got %+v, err %v", got, err)
			}
			if err := st.DeleteProvider(ctx, "shared"); err != nil {
				t.Fatalf("delete provider: %v", err)
			}
			if _, err := st.GetProvider(ctx, "shared"); !errors.Is(err, perchline.ErrProviderNotFound) {
				t.Fatalf("get after delete: %v, want ErrProviderNotFound", err)
			}

			// ListProviders is a query: it returns an empty map, never an error.
			providers, err := st.ListProviders(ctx)
			if err != nil {
				t.Fatalf("list providers: %v", err)
			}
			if len(providers) != 0 {
				t.Fatalf("ListProviders returned %d providers, want 0", len(providers))
			}
		})
	}
}

// TestStoreConformanceDeleteOperatorMissingID: a delete on a missing operator
// id returns the typed ErrOperatorNotFound sentinel, never a silent no-op, on
// every implementation.
func TestStoreConformanceDeleteOperatorMissingID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.DeleteOperator(ctx, "ghost")
			if err == nil {
				t.Fatal("delete on missing id returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("delete error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			// The rejected delete materializes nothing.
			if _, err := st.GetOperator(ctx, "ghost"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("get after rejected delete: %v, want ErrOperatorNotFound", err)
			}
		})
	}
}

// TestStoreConformanceListingMethodsUnknownID pins the listing half of the
// documented contract: listing methods are queries, never mutations. A filter
// that matches nothing — including an id that does not exist — returns an
// empty result and never an error, on every implementation.
func TestStoreConformanceListingMethodsUnknownID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			ops, err := st.ListOperators(ctx, perchline.ListOpts{})
			if err != nil {
				t.Fatalf("ListOperators: %v", err)
			}
			if len(ops) != 0 {
				t.Fatalf("ListOperators returned %d operators, want 0", len(ops))
			}

			runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "ghost"})
			if err != nil {
				t.Fatalf("ListRuns: %v", err)
			}
			if len(runs) != 0 {
				t.Fatalf("ListRuns on an unknown operator returned %d runs, want 0", len(runs))
			}

			events, err := st.ListEvents(ctx, "ghost-run", 0)
			if err != nil {
				t.Fatalf("ListEvents: %v", err)
			}
			if len(events) != 0 {
				t.Fatalf("ListEvents on an unknown run returned %d events, want 0", len(events))
			}

			secrets, err := st.ListSecrets(ctx)
			if err != nil {
				t.Fatalf("ListSecrets: %v", err)
			}
			if len(secrets) != 0 {
				t.Fatalf("ListSecrets returned %d entries, want 0", len(secrets))
			}
		})
	}
}

// TestStoreConformanceSecretsDomain pins the secret-domain half of the
// documented contract on both stores: the secret methods are upsert-shaped
// rather than registry-shaped. SeedSecret is a no-op on a stored name, SetSecret
// upserts the manual value, DeleteSecret clears the manual override and is
// idempotent (an unknown name returns nil), and ResolveSecret reports absence
// through its bool return — no method reports a missing name with an error.
func TestStoreConformanceSecretsDomain(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			// An unknown name resolves to absence, never an error, and the
			// registry starts empty.
			if v, ok := st.ResolveSecret(ctx, "GHOST_TOKEN"); ok || v != "" {
				t.Fatalf("ResolveSecret on unknown name = (%q, %t), want (\"\", false)", v, ok)
			}

			// SeedSecret inserts the environment value ...
			if err := st.SeedSecret(ctx, "SEED_TOKEN", "env-value"); err != nil {
				t.Fatalf("seed secret: %v", err)
			}
			if v, ok := st.ResolveSecret(ctx, "SEED_TOKEN"); !ok || v != "env-value" {
				t.Fatalf("ResolveSecret after seed = (%q, %t), want (env-value, true)", v, ok)
			}
			// ... and is a no-op when the name is already stored: stored wins.
			if err := st.SeedSecret(ctx, "SEED_TOKEN", "replacement"); err != nil {
				t.Fatalf("second seed: %v", err)
			}
			if v, ok := st.ResolveSecret(ctx, "SEED_TOKEN"); !ok || v != "env-value" {
				t.Fatalf("second seed overwrote the stored value: (%q, %t), want (env-value, true)", v, ok)
			}

			// SetSecret is an upsert: it creates the manual value with no prior
			// row, and overwrites an existing manual value.
			if err := st.SetSecret(ctx, "SET_TOKEN", "manual-one"); err != nil {
				t.Fatalf("set secret: %v", err)
			}
			if err := st.SetSecret(ctx, "SET_TOKEN", "manual-two"); err != nil {
				t.Fatalf("overwrite secret: %v", err)
			}
			if v, ok := st.ResolveSecret(ctx, "SET_TOKEN"); !ok || v != "manual-two" {
				t.Fatalf("ResolveSecret after re-set = (%q, %t), want (manual-two, true)", v, ok)
			}

			// A manual override wins over the environment value at resolution
			// time, and DeleteSecret clears it, falling back to the environment
			// value (or to absence when nothing remains).
			if err := st.SetSecret(ctx, "SEED_TOKEN", "manual-override"); err != nil {
				t.Fatalf("set secret over a seeded name: %v", err)
			}
			if v, ok := st.ResolveSecret(ctx, "SEED_TOKEN"); !ok || v != "manual-override" {
				t.Fatalf("ResolveSecret = (%q, %t), want (manual-override, true)", v, ok)
			}
			if err := st.DeleteSecret(ctx, "SEED_TOKEN"); err != nil {
				t.Fatalf("delete secret: %v", err)
			}
			if v, ok := st.ResolveSecret(ctx, "SEED_TOKEN"); !ok || v != "env-value" {
				t.Fatalf("ResolveSecret after delete = (%q, %t), want (env-value, true)", v, ok)
			}
			if err := st.DeleteSecret(ctx, "SET_TOKEN"); err != nil {
				t.Fatalf("delete secret: %v", err)
			}

			// A manual-only name is gone entirely once its override is deleted
			// (both stores drop the row when nothing else remains), while the
			// env-seeded name lingers as metadata only.
			metas, err := st.ListSecrets(ctx)
			if err != nil {
				t.Fatalf("list secrets: %v", err)
			}
			if len(metas) != 1 || metas[0].Name != "SEED_TOKEN" || !metas[0].HasEnv || metas[0].HasManual {
				t.Fatalf("ListSecrets = %+v, want exactly one env-only entry for SEED_TOKEN", metas)
			}

			// DeleteSecret is idempotent: an unknown name returns nil, not a
			// typed not-found sentinel, and it adds no trace to the listing.
			if err := st.DeleteSecret(ctx, "GHOST_TOKEN"); err != nil {
				t.Fatalf("DeleteSecret on an unknown name: %v, want nil", err)
			}
			if v, ok := st.ResolveSecret(ctx, "GHOST_TOKEN"); ok || v != "" {
				t.Fatalf("ResolveSecret after rejected delete = (%q, %t), want (\"\", false)", v, ok)
			}
			metas, err = st.ListSecrets(ctx)
			if err != nil {
				t.Fatalf("list secrets: %v", err)
			}
			if len(metas) != 1 {
				t.Fatalf("ListSecrets returned %d entries after a rejected delete, want 1 (unchanged)", len(metas))
			}
		})
	}
}

// TestStoreConformanceUpdateRunMissingID: an update on a missing run id
// must return the typed ErrRunNotFound sentinel and must not create the row.
func TestStoreConformanceUpdateRunMissingID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			r := &perchline.Run{ID: "ghost", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning}
			err := st.UpdateRun(ctx, r)
			if err == nil {
				t.Fatal("update on missing id returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("update error %v (%T) does not match ErrRunNotFound", err, err)
			}
			// No row may have been materialized by the failed update.
			if _, err := st.GetRun(ctx, "ghost"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("get after failed update: %v, want ErrRunNotFound", err)
			}
		})
	}
}

// TestStoreConformanceSetContainerIDMissingRun: SetContainerID on a missing
// run must return ErrRunNotFound (never a silent no-op).
func TestStoreConformanceSetContainerIDMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.SetContainerID(ctx, "ghost", "ctr-1")
			if err == nil {
				t.Fatal("SetContainerID on missing run returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID error %v (%T) does not match ErrRunNotFound", err, err)
			}
		})
	}
}

// TestStoreConformanceAppendEventMissingRun: AppendEvent on a missing run id
// must return the typed ErrRunNotFound sentinel (never a raw driver error and
// never a silently created event stream) and must record no events.
func TestStoreConformanceAppendEventMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "ghost", Type: perchline.EventText, Data: `{}`})
			if err == nil {
				t.Fatal("AppendEvent on missing run returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("AppendEvent error %v (%T) does not match ErrRunNotFound", err, err)
			}
			// No event stream may have been materialized by the failed append.
			events, err := st.ListEvents(ctx, "ghost", 0)
			if err != nil {
				t.Fatalf("list events after failed append: %v", err)
			}
			if len(events) != 0 {
				t.Fatalf("ListEvents returned %d events after a failed append, want 0", len(events))
			}
		})
	}
}

// TestStoreConformanceMissingIDLookups: GetRun and GetOperator on a missing
// id must return the typed sentinels, not ad-hoc error strings.
func TestStoreConformanceMissingIDLookups(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if _, err := st.GetOperator(ctx, "ghost"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("GetOperator on missing id: %v, want ErrOperatorNotFound", err)
			}
			if _, err := st.GetRun(ctx, "ghost"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("GetRun on missing id: %v, want ErrRunNotFound", err)
			}
		})
	}
}

// TestStoreConformanceHappyPathUpdate: the update and SetContainerID paths
// behave identically on both stores — an update on an existing row applies,
// and an empty incoming container_id preserves the stored one (it must not
// wipe the ID the launcher recorded).
func TestStoreConformanceHappyPathUpdate(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("live")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			if err := st.SetContainerID(ctx, "nope", "ctr"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID on missing run: %v, want ErrRunNotFound", err)
			}

			a := &perchline.Run{ID: "r-live", OperatorID: "live", Trigger: "http", Status: perchline.StatusRunning, ContainerID: "ctr-1"}
			if err := st.InsertRun(ctx, a); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// Update applies: status and output persist.
			a.Status = perchline.StatusOK
			a.Output = "done"
			if err := st.UpdateRun(ctx, a); err != nil {
				t.Fatalf("update run: %v", err)
			}
			got, err := st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.Status != perchline.StatusOK || got.Output != "done" {
				t.Fatalf("run round-trip mismatch: %+v", got)
			}
			if got.ContainerID != "ctr-1" {
				t.Fatalf("container_id = %q, want ctr-1", got.ContainerID)
			}

			// An update carrying an empty container_id preserves the stored one.
			a.Status = perchline.StatusError
			a.ContainerID = ""
			if err := st.UpdateRun(ctx, a); err != nil {
				t.Fatalf("update run: %v", err)
			}
			got, err = st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.ContainerID != "ctr-1" {
				t.Fatalf("container_id = %q after empty update, want it preserved as ctr-1", got.ContainerID)
			}
			if got.Status != perchline.StatusError {
				t.Fatalf("status = %q, want error", got.Status)
			}

			// SetContainerID on an existing run applies.
			if err := st.SetContainerID(ctx, "r-live", "ctr-2"); err != nil {
				t.Fatalf("set container id: %v", err)
			}
			got, err = st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.ContainerID != "ctr-2" {
				t.Fatalf("container_id = %q, want ctr-2", got.ContainerID)
			}
		})
	}
}

// TestStoreConformanceDeletedOperatorVisibility pins the delete and visibility
// rules the OperatorStore contract documents, on both stores: a delete is a soft
// delete, so the operator and its runs stay readable by id but disappear from
// every listing, and a second delete on the same id is the typed sentinel
// rather than a no-op.
func TestStoreConformanceDeletedOperatorVisibility(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			for _, id := range []string{"live", "gone"} {
				if err := st.CreateOperator(ctx, newTestOperator(id)); err != nil {
					t.Fatalf("create operator %q: %v", id, err)
				}
				r := &perchline.Run{ID: "r-" + id, OperatorID: id, Trigger: "http", Status: perchline.StatusRunning}
				if err := st.InsertRun(ctx, r); err != nil {
					t.Fatalf("insert run under %q: %v", id, err)
				}
			}
			if err := st.DeleteOperator(ctx, "gone"); err != nil {
				t.Fatalf("delete operator: %v", err)
			}

			// The deleted operator and its run are hidden from the listings ...
			ops, err := st.ListOperators(ctx, perchline.ListOpts{})
			if err != nil {
				t.Fatalf("list operators: %v", err)
			}
			if len(ops) != 1 || ops[0].ID != "live" {
				t.Fatalf("ListOperators = %v, want only the live operator", ops)
			}
			if runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "gone"}); err != nil {
				t.Fatalf("list runs of a deleted operator: %v", err)
			} else if len(runs) != 0 {
				t.Fatalf("ListRuns under a deleted operator returned %d runs, want 0", len(runs))
			}

			// ... while the by-id lookups still return them.
			if got, err := st.GetOperator(ctx, "gone"); err != nil || got == nil || got.DeletedAt == nil {
				t.Fatalf("GetOperator on a deleted operator = (%v, %v), want the record with a delete marker", got, err)
			}
			if got, err := st.GetRun(ctx, "r-gone"); err != nil || got == nil {
				t.Fatalf("GetRun on a run under a deleted operator = (%v, %v), want the run", got, err)
			}

			// A second delete is the typed sentinel, not a no-op: the id is no
			// longer a live operator.
			if err := st.DeleteOperator(ctx, "gone"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("second delete error %v, want ErrOperatorNotFound", err)
			}

			// An update replaces the stored record in full, the delete marker
			// included, so an update carrying a nil DeletedAt revives the
			// operator on both stores.
			revived := newTestOperator("gone")
			if err := st.UpdateOperator(ctx, revived); err != nil {
				t.Fatalf("update a deleted operator: %v", err)
			}
			got, err := st.GetOperator(ctx, "gone")
			if err != nil {
				t.Fatalf("get operator: %v", err)
			}
			if got.DeletedAt != nil {
				t.Fatalf("delete marker survived the update: %+v", got)
			}
			if ops, err := st.ListOperators(ctx, perchline.ListOpts{}); err != nil {
				t.Fatalf("list operators: %v", err)
			} else if len(ops) != 2 {
				t.Fatalf("ListOperators returned %d operators after the update, want 2", len(ops))
			}
		})
	}
}

// snapshotFixture returns an operator record whose reference-carrying fields
// (the four Perms slices, the Imports map, DelegateTargets, and the
// ModelOpts pointer fields) plus the Schedule pointer are all populated, and
// returns the caller-side record alongside the expected original values so
// the mutability scenarios can mutate the caller-side copy and compare.
func snapshotFixture() (*perchline.Operator, func(*perchline.Operator)) {
	temp := 0.5
	maxTok := 100
	a := &perchline.Operator{
		ID:      "snapshot",
		Name:    "Op snapshot",
		Prompt:  "p",
		Model:   "anthropic/claude-sonnet-4-6",
		Enabled: true,
		Source:  perchline.SourceAPI,
	}
	a.Permissions = perchline.Perms{
		Net:   []string{"NET=original"},
		Read:  []string{"/original/read"},
		Write: []string{"/original/write"},
		Env:   []string{"NET=original"},
	}
	a.Imports = map[string]string{"mail": "file:///original"}
	a.DelegateTargets = []string{"peer-original"}
	a.ModelOpts = perchline.ModelOpts{Temperature: &temp, MaxTokens: &maxTok}
	a.Schedule = &perchline.Schedule{Cron: "0 9 * * *"}
	// mutateAll writes through every reference-carrying field of the record,
	// including the pointees of Schedule and the ModelOpts pointer fields.
	mutateAll := func(r *perchline.Operator) {
		r.Permissions.Net[0] = "NET=MUTATED"
		r.Permissions.Read[0] = "/MUTATED/read"
		r.Permissions.Write[0] = "/MUTATED/write"
		r.Permissions.Env[0] = "NET=MUTATED"
		r.Imports["mail"] = "file:///MUTATED"
		r.DelegateTargets[0] = "peer-MUTATED"
		*r.ModelOpts.Temperature = 99
		*r.ModelOpts.MaxTokens = 9999
		r.Schedule.Cron = "MUTATED"
	}
	return a, mutateAll
}

// assertSnapshot asserts the record carries the original values written at
// create time: a mutation made through a record the caller held — the one
// handed to CreateOperator or one returned by a read — must never reach the
// stored state, on either store.
func assertSnapshot(t *testing.T, label string, got *perchline.Operator) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: store returned a nil record", label)
	}
	fail := func(format string, args ...any) {
		t.Errorf("%s: %s", label, fmt.Sprintf(format, args...))
	}
	checks := func(name string, s []string, wantVal string) {
		if len(s) != 1 || s[0] != wantVal {
			fail("%s = %v, want [%s]", name, s, wantVal)
		}
	}
	checks("Permissions.Net", got.Permissions.Net, "NET=original")
	checks("Permissions.Read", got.Permissions.Read, "/original/read")
	checks("Permissions.Write", got.Permissions.Write, "/original/write")
	checks("Permissions.Env", got.Permissions.Env, "NET=original")
	if v, ok := got.Imports["mail"]; !ok || v != "file:///original" {
		fail("Imports[mail] = %q (present=%t), want file:///original", v, ok)
	}
	checks("DelegateTargets", got.DelegateTargets, "peer-original")
	if got.ModelOpts.Temperature == nil || *got.ModelOpts.Temperature != 0.5 {
		fail("ModelOpts.Temperature = %v, want 0.5", got.ModelOpts.Temperature)
	}
	if got.ModelOpts.MaxTokens == nil || *got.ModelOpts.MaxTokens != 100 {
		fail("ModelOpts.MaxTokens = %v, want 100", got.ModelOpts.MaxTokens)
	}
	if got.Schedule == nil || got.Schedule.Cron != "0 9 * * *" {
		fail("Schedule = %+v, want Cron 0 9 * * *", got.Schedule)
	}
}

// TestStoreConformanceOperatorRecordMutability: a Store implementation must
// hand out detached snapshots, not records that alias the caller's slices,
// maps, and pointers. Mutating the record handed to CreateOperator, or a
// record returned from GetOperator or ListOperators — through the slices,
// the map, or the Schedule and ModelOpts pointer fields — must leave the
// stored state untouched, and a later read must return the original values
// on both stores with the same assertions.
func TestStoreConformanceOperatorRecordMutability(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			// A record handed to CreateOperator is a snapshot, not an alias:
			// mutating the caller's copy after the write must not change the
			// stored record.
			base, mutateAll := snapshotFixture()
			if err := st.CreateOperator(ctx, base); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			mutateAll(base)
			got, err := st.GetOperator(ctx, "snapshot")
			if err != nil {
				t.Fatalf("get operator: %v", err)
			}
			assertSnapshot(t, "create-then-mutate-input", got)

			// A record returned from GetOperator is a snapshot, not an alias:
			// mutating the returned record — through the slices, the map, and
			// the pointer fields — must not change the stored record, and a
			// later read must show the original values.
			got.Permissions.Env[0] = "NET=MUTATED"
			got.Imports["mail"] = "file:///MUTATED"
			got.DelegateTargets[0] = "peer-MUTATED"
			*got.ModelOpts.Temperature = 99
			*got.ModelOpts.MaxTokens = 9999
			got.Schedule.Cron = "MUTATED"
			again, err := st.GetOperator(ctx, "snapshot")
			if err != nil {
				t.Fatalf("get operator after mutation: %v", err)
			}
			assertSnapshot(t, "mutate-returned-record", again)

			// The same holds for ListOperators: mutating a listed record must
			// not reach the stored record, and a later list must show the
			// original values.
			ops, err := st.ListOperators(ctx, perchline.ListOpts{})
			if err != nil {
				t.Fatalf("list operators: %v", err)
			}
			var listed *perchline.Operator
			for _, o := range ops {
				if o.ID == "snapshot" {
					listed = o
				}
			}
			if listed == nil {
				t.Fatal("ListOperators did not return the snapshot operator")
			}
			mutateAll(listed)
			ops, err = st.ListOperators(ctx, perchline.ListOpts{})
			if err != nil {
				t.Fatalf("list operators after mutation: %v", err)
			}
			for _, o := range ops {
				if o.ID == "snapshot" {
					listed = o
				}
			}
			if listed == nil {
				t.Fatal("ListOperators did not return the snapshot operator after mutation")
			}
			assertSnapshot(t, "mutate-listed-record", listed)

			// ListOperators must not change ordering or filtering behaviour:
			// the Enabled and Scheduled filters still match the record, and
			// the Scheduled=false filter still excludes it.
			enabled, scheduled := true, true
			filtered, err := st.ListOperators(ctx, perchline.ListOpts{Enabled: &enabled, Scheduled: &scheduled})
			if err != nil {
				t.Fatalf("list operators with Enabled/Scheduled filters: %v", err)
			}
			found := false
			for _, o := range filtered {
				if o.ID == "snapshot" {
					found = true
				}
			}
			if !found {
				t.Fatal("Enabled/Scheduled filter dropped the snapshot operator")
			}
			unscheduled := false
			filtered, err = st.ListOperators(ctx, perchline.ListOpts{Enabled: &enabled, Scheduled: &unscheduled})
			if err != nil {
				t.Fatalf("list operators with Scheduled=false filter: %v", err)
			}
			for _, o := range filtered {
				if o.ID == "snapshot" {
					t.Fatal("Scheduled=false filter returned the scheduled snapshot operator")
				}
			}
		})
	}
}
