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

// TestStoreConformanceOperatorRecordsAreDetachedSnapshots pins the snapshot
// contract of the operator domain on both stores: a record a caller hands to
// CreateOperator or UpdateOperator, and a record handed back by GetOperator
// or ListOperators, never alias stored state. The caller may mutate every
// field of the record it holds — including writing through the Schedule and
// ModelOpts pointers — and the stored record must not change, and the next
// read must keep returning the original values. A store that shares slices,
// maps, or pointers between the stored record and the returned one fails
// this scenario on one implementation and not the other.
func TestStoreConformanceOperatorRecordsAreDetachedSnapshots(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			temp := 0.5
			maxTok := 128
			a := &perchline.Operator{
				ID:        "snapshot",
				Name:      "Snap",
				Prompt:    "p",
				Model:     "anthropic/claude-sonnet-4-6",
				ModelOpts: perchline.ModelOpts{Temperature: &temp, MaxTokens: &maxTok},
				Permissions: perchline.Perms{
					Net:   []string{"example.com"},
					Read:  []string{"/read"},
					Write: []string{"/write"},
					Env:   []string{"NET=original"},
				},
				Imports:         map[string]string{"mail": "file:///original"},
				DelegateTargets: []string{"delegate"},
				Schedule:        &perchline.Schedule{Cron: "0 9 * * *"},
				Enabled:         true,
				Source:          perchline.SourceAPI,
			}
			if err := st.CreateOperator(ctx, a); err != nil {
				t.Fatalf("create operator: %v", err)
			}

			// Mutating the record that was handed to CreateOperator — through
			// its slices, its map, and through its Schedule and ModelOpts
			// pointers — must not reach the stored record: a later read keeps
			// returning the original values.
			a.Name = "MUTATED"
			a.Permissions.Env[0] = "NET=MUTATED"
			a.Imports["mail"] = "file:///MUTATED"
			a.DelegateTargets[0] = "MUTATED"
			a.Schedule.Cron = "0 0 * * 1"
			*a.ModelOpts.Temperature = 0.9

			got, err := st.GetOperator(ctx, "snapshot")
			if err != nil {
				t.Fatalf("get operator: %v", err)
			}
			if got.Name != "Snap" {
				t.Fatalf("name = %q, want Snap (the create must snapshot the record)", got.Name)
			}
			if len(got.Permissions.Env) != 1 || got.Permissions.Env[0] != "NET=original" {
				t.Fatalf("permissions.env = %v, want [NET=original] (the create must snapshot the record)", got.Permissions.Env)
			}
			if got.Imports["mail"] != "file:///original" {
				t.Fatalf("imports.mail = %q, want file:///original (the create must snapshot the record)", got.Imports["mail"])
			}
			if len(got.DelegateTargets) != 1 || got.DelegateTargets[0] != "delegate" {
				t.Fatalf("delegate targets = %v, want [delegate] (the create must snapshot the record)", got.DelegateTargets)
			}
			if got.Schedule == nil || got.Schedule.Cron != "0 9 * * *" {
				t.Fatalf("schedule = %+v, want cron %q (the create must snapshot the record)", got.Schedule, "0 9 * * *")
			}
			if got.ModelOpts.Temperature == nil || *got.ModelOpts.Temperature != 0.5 {
				t.Fatalf("model_opts.temperature = %v, want 0.5 (the create must snapshot the record)", got.ModelOpts.Temperature)
			}

			// Mutating a record returned from GetOperator — again through its
			// slices, its map, and its pointer fields — must not change the
			// stored record: the next read keeps returning the original
			// values.
			got.Name = "REWRITTEN"
			got.Permissions.Env[0] = "NET=REWRITTEN"
			got.Imports["mail"] = "file:///REWRITTEN"
			got.DelegateTargets[0] = "REWRITTEN"
			got.Schedule.Cron = "0 0 * * 2"
			*got.ModelOpts.Temperature = 0.1
			*got.ModelOpts.MaxTokens = 7

			again, err := st.GetOperator(ctx, "snapshot")
			if err != nil {
				t.Fatalf("re-read operator: %v", err)
			}
			if again.Name != "Snap" {
				t.Fatalf("name = %q, want Snap (a returned record must be detached from the stored one)", again.Name)
			}
			if len(again.Permissions.Env) != 1 || again.Permissions.Env[0] != "NET=original" {
				t.Fatalf("permissions.env = %v, want [NET=original] (a returned record must be detached from the stored one)", again.Permissions.Env)
			}
			if again.Imports["mail"] != "file:///original" {
				t.Fatalf("imports.mail = %q, want file:///original (a returned record must be detached from the stored one)", again.Imports["mail"])
			}
			if again.ModelOpts.Temperature == nil || *again.ModelOpts.Temperature != 0.5 {
				t.Fatalf("model_opts.temperature = %v, want 0.5 (a returned record must be detached from the stored one)", again.ModelOpts.Temperature)
			}
			if again.ModelOpts.MaxTokens == nil || *again.ModelOpts.MaxTokens != 128 {
				t.Fatalf("model_opts.max_tokens = %v, want 128 (a returned record must be detached from the stored one)", again.ModelOpts.MaxTokens)
			}
			if again.Schedule == nil || again.Schedule.Cron != "0 9 * * *" {
				t.Fatalf("schedule = %+v, want cron %q (a returned record must be detached from the stored one)", again.Schedule, "0 9 * * *")
			}

			// The same holds for the listing path: mutating a record returned
			// from ListOperators must not change the stored record either.
			ops, err := st.ListOperators(ctx, perchline.ListOpts{})
			if err != nil {
				t.Fatalf("list operators: %v", err)
			}
			if len(ops) != 1 || ops[0].ID != "snapshot" {
				t.Fatalf("ListOperators = %d operators, want 1 for id snapshot", len(ops))
			}
			ops[0].Permissions.Env[0] = "NET=LISTED"
			ops[0].Imports["mail"] = "file:///LISTED"
			if ops[0].Schedule != nil {
				ops[0].Schedule.Cron = "0 0 * * 3"
			}
			if ops[0].ModelOpts.Temperature != nil {
				*ops[0].ModelOpts.Temperature = 0.2
			}

			third, err := st.GetOperator(ctx, "snapshot")
			if err != nil {
				t.Fatalf("get operator after the listed mutation: %v", err)
			}
			if third.Permissions.Env[0] != "NET=original" {
				t.Fatalf("permissions.env = %v, want [NET=original] (a listed record must be detached from the stored one)", third.Permissions.Env)
			}
			if third.Imports["mail"] != "file:///original" {
				t.Fatalf("imports.mail = %q, want file:///original (a listed record must be detached from the stored one)", third.Imports["mail"])
			}
			if third.Schedule == nil || third.Schedule.Cron != "0 9 * * *" {
				t.Fatalf("schedule = %+v, want cron %q (a listed record must be detached from the stored one)", third.Schedule, "0 9 * * *")
			}
			if third.ModelOpts.Temperature == nil || *third.ModelOpts.Temperature != 0.5 {
				t.Fatalf("model_opts.temperature = %v, want 0.5 (a listed record must be detached from the stored one)", third.ModelOpts.Temperature)
			}
		})
	}
}
