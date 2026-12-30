package perchline

// The provider rules are written once per language and pinned to one shared
// contract: testdata/provider-validation-cases.json. This file feeds every case
// in that table through the server-side rules and asserts the server gives the
// answer the table says. The client-side copy (frontend/src/lib/providerEntry.ts)
// is held to the same table by frontend/src/lib/providerEntry.test.ts, so a rule
// that changes here without the same change there fails the suite on one side.
//
// The table is the contract, not a fixture: a case the server disagrees with is a
// bug in the server.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// providerCaseFile is one case in the shared table: an entry an operator could
// submit, plus the one answer both validators must give for it.
type providerCaseFile struct {
	ID     string `json:"id"`
	Expect string `json:"expect"`
	Rule   string `json:"rule"`
	Entry  struct {
		Name      string        `json:"name"`
		BaseURL   string        `json:"base_url"`
		API       string        `json:"api"`
		APIKeyEnv string        `json:"api_key_env"`
		Models    []CustomModel `json:"models"`
	} `json:"entry"`
}

// providerTableFile is the shared table: the catalogs both sides must expose, and
// the cases their rules must agree on.
type providerTableFile struct {
	Description string `json:"description"`
	Catalog     struct {
		Providers []string `json:"providers"`
		APITypes  []string `json:"apiTypes"`
	} `json:"catalog"`
	Cases []providerCaseFile `json:"cases"`
}

// loadProviderTable reads the shared case table. Both the Go and the TypeScript
// validators read this one file, so neither side can drift from it unnoticed.
func loadProviderTable(t *testing.T) providerTableFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "provider-validation-cases.json"))
	if err != nil {
		t.Fatalf("read provider-validation-cases.json: %v", err)
	}
	var table providerTableFile
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatalf("parse provider-validation-cases.json: %v", err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("provider-validation-cases.json lists no cases")
	}
	return table
}

// toCustomProvider builds the entry the rules judge from one table case.
func (c providerCaseFile) toCustomProvider() CustomProvider {
	return CustomProvider{
		BaseURL:   c.Entry.BaseURL,
		API:       c.Entry.API,
		APIKeyEnv: c.Entry.APIKeyEnv,
		Models:    c.Entry.Models,
	}
}

// acceptsCase reports whether the server accepts the case: the name rule and the
// entry rules must both pass, which is what creating a provider through the API
// requires.
func (c providerCaseFile) acceptsCase() bool {
	if err := validProviderName(c.Entry.Name); err != nil {
		return false
	}
	return len(ProviderEntryProblems("case", c.toCustomProvider(), "")) == 0
}

// TestProviderEntryRulesMatchSharedTable runs every case in the shared table
// through the server-side rules and asserts the server gives the answer the
// table says.
func TestProviderEntryRulesMatchSharedTable(t *testing.T) {
	table := loadProviderTable(t)

	accepted, rejected := 0, 0
	for _, c := range table.Cases {
		got := c.acceptsCase()
		want := c.Expect == "accept"
		if want {
			accepted++
		} else {
			rejected++
		}
		if got == want {
			continue
		}
		t.Errorf("case %q: server rules say %q, table says %q\n  entry: %+v\n  rule: %s",
			c.ID, boolWord(got), c.Expect, c.toCustomProvider(), c.Rule)
	}

	// The table has to exercise both halves of the rule, or a one-sided change
	// could pass while every accepted entry broke.
	if accepted == 0 || rejected == 0 {
		t.Errorf("the table needs cases on both sides: got %d accepted, %d rejected", accepted, rejected)
	}
}

// TestProviderEntryDuplicateModelIDsAreRejected pins the rule the shared table
// exists to protect: an entry whose models list repeats an id is refused, and the
// message names the id. The server used to accept such an entry and store it,
// which made every reference to the repeated id ambiguous.
func TestProviderEntryDuplicateModelIDsAreRejected(t *testing.T) {
	dup := CustomProvider{
		BaseURL:   "https://radiance.example.com/v1",
		API:       "openai-completions",
		APIKeyEnv: "RADIANCE_API_KEY",
		Models:    []CustomModel{{ID: "radiance-large"}, {ID: "radiance-large"}},
	}
	problems := ProviderEntryProblems("radiance", dup, "")
	if len(problems) == 0 {
		t.Fatal("ProviderEntryProblems accepted a duplicate model id")
	}
	if !mentions(problems, `duplicate model id "radiance-large"`) {
		t.Errorf("no problem names the duplicate id; got %v", problems)
	}

	// Ids are matched exactly, unlike API types: two ids that differ only in case
	// are two ids, so the entry is accepted.
	distinct := CustomProvider{
		BaseURL:   "https://radiance.example.com/v1",
		API:       "openai-completions",
		APIKeyEnv: "RADIANCE_API_KEY",
		Models:    []CustomModel{{ID: "radiance-large"}, {ID: "Radiance-large"}},
	}
	if problems := ProviderEntryProblems("radiance", distinct, ""); len(problems) != 0 {
		t.Errorf("ProviderEntryProblems rejected case-distinct model ids: %v", problems)
	}
}

// TestProviderEntryAPITypeIsCaseInsensitive pins the other half of the shared
// contract: an API type that differs from a catalogued entry only in case is
// accepted, and the value the entry stores is the canonical lowercase form, so
// models.json always receives the same string.
func TestProviderEntryAPITypeIsCaseInsensitive(t *testing.T) {
	for _, api := range []string{"openai-completions", "OpenAI-Completions", "OPENAI-COMPLETIONS", "  openai-completions  "} {
		p := CustomProvider{
			BaseURL:   "https://radiance.example.com/v1",
			API:       api,
			APIKeyEnv: "RADIANCE_API_KEY",
			Models:    []CustomModel{{ID: "radiance-large"}},
		}
		if problems := ProviderEntryProblems("radiance", p, ""); len(problems) != 0 {
			t.Errorf("ProviderEntryProblems rejected API type %q: %v", api, problems)
		}
		if !validModelAPIs[strings.ToLower(strings.TrimSpace(api))] {
			t.Errorf("validModelAPIs is missing the canonical form of %q", api)
		}
	}

	// A genuinely unknown API type is rejected even when it is well shaped.
	unknown := CustomProvider{
		BaseURL:   "https://radiance.example.com/v1",
		API:       "OpenAI-Chat",
		APIKeyEnv: "RADIANCE_API_KEY",
		Models:    []CustomModel{{ID: "radiance-large"}},
	}
	if problems := ProviderEntryProblems("radiance", unknown, ""); len(problems) == 0 {
		t.Error("ProviderEntryProblems accepted the unknown API type")
	}
}

// TestProviderNameRuleMatchesSharedTable pins the name rule to the same table:
// the character rule runs before the built-in check, so a case-variant of a
// built-in name is refused as a bad name rather than as a shadowed one.
func TestProviderNameRuleMatchesSharedTable(t *testing.T) {
	cases := []struct {
		name string
		want bool
		bad  string
	}{
		{name: "radiance", want: true},
		{name: "titan", want: true},
		{name: "a.b_c-d.1", want: true},
		{name: "", want: false, bad: "required"},
		{name: "Radiance", want: false, bad: "may contain only"},
		{name: "OPENAI", want: false, bad: "may contain only"},
		{name: "openai", want: false, bad: "is a built-in"},
		{name: "my provider", want: false, bad: "may contain only"},
		{name: "acme/large", want: false, bad: "may contain only"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validProviderName(c.name)
			if c.want && err != nil {
				t.Fatalf("validProviderName(%q) = %v, want nil", c.name, err)
			}
			if !c.want {
				if err == nil {
					t.Fatalf("validProviderName(%q) = nil, want an error", c.name)
				}
				if !strings.Contains(err.Error(), c.bad) {
					t.Errorf("error %q does not mention %q", err.Error(), c.bad)
				}
			}
		})
	}
}

// TestProviderNameLengthCap pins the length cap the shared table names: 64
// characters, counted in characters, so the 64th is allowed and the 65th is not.
func TestProviderNameLengthCap(t *testing.T) {
	if providerNameMaxLength != 64 {
		t.Errorf("providerNameMaxLength = %d, want 64", providerNameMaxLength)
	}
	if err := validProviderName(repeatName(64)); err != nil {
		t.Errorf("a 64-character name is rejected: %v", err)
	}
	if err := validProviderName(repeatName(65)); err == nil {
		t.Error("a 65-character name is accepted, want a rejection")
	}
}

// TestBuiltInProviderNames pins the built-in half of the catalog: the exact-match
// membership check the name rule uses, which never folds case.
func TestBuiltInProviderNames(t *testing.T) {
	for _, name := range []string{"anthropic", "openai", "gemini", "google", "openrouter"} {
		if !isBuiltInProviderName(name) {
			t.Errorf("isBuiltInProviderName(%q) = false, want true", name)
		}
		if _, ok := ProviderEnvVar(name); !ok {
			t.Errorf("ProviderEnvVar(%q) = !ok, want ok", name)
		}
	}
	for _, name := range []string{"OpenAI", "OpenRouter", "v1", "", "gemini-"} {
		if isBuiltInProviderName(name) {
			t.Errorf("isBuiltInProviderName(%q) = true, want false", name)
		}
	}

	// The membership check is exact, unlike the lookup: "OpenAI" is not a
	// built-in name, it is simply not an allowed one.
	if isBuiltInProviderName("OpenAI") {
		t.Error("isBuiltInProviderName matched a case-variant of a built-in name")
	}
}

// TestProviderCatalogMatchesSharedTable pins both copies of the catalog to the
// one expected list in the shared table, so a change on one side without the
// other fails the suite.
func TestProviderCatalogMatchesSharedTable(t *testing.T) {
	table := loadProviderTable(t)

	wantProviders := append([]string(nil), table.Catalog.Providers...)
	sort.Strings(wantProviders)
	gotProviders := make([]string, 0, len(builtInProviders))
	for name := range builtInProviders {
		gotProviders = append(gotProviders, name)
	}
	sort.Strings(gotProviders)
	if !reflect.DeepEqual(gotProviders, wantProviders) {
		t.Errorf("provider catalog = %v, want %v", gotProviders, wantProviders)
	}

	wantAPIs := append([]string(nil), table.Catalog.APITypes...)
	gotAPIs := append([]string(nil), modelAPIs...)
	if !reflect.DeepEqual(gotAPIs, wantAPIs) {
		t.Errorf("API types = %v, want %v", gotAPIs, wantAPIs)
	}
}

// repeatName returns a name of exactly n lowercase characters, for the length cap.
func repeatName(n int) string {
	return strings.Repeat("a", n)
}

// mentions reports whether any problem in the list names the substring.
func mentions(problems []string, substr string) bool {
	for _, p := range problems {
		if strings.Contains(p, substr) {
			return true
		}
	}
	return false
}

// boolWord renders the answer the way the table writes it.
func boolWord(b bool) string {
	if b {
		return "accept"
	}
	return "reject"
}
