package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// newGroupTestDataSource wires a groupDataSource to a mock API serving the
// given groups from the list endpoint.
func newGroupTestDataSource(t *testing.T, groups []client.Group) *groupDataSource {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			_ = json.NewEncoder(w).Encode(client.LoginResponse{Token: "test-token"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"groups": groups})
	}))
	t.Cleanup(srv.Close)

	c, err := client.New(client.Config{Endpoint: srv.URL, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return &groupDataSource{client: c}
}

func TestGroupDataSourceSchema(t *testing.T) {
	ds := NewGroupDataSource()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("group schema errors: %v", resp.Diagnostics)
	}
	// Both lookup keys are Optional+Computed: whichever one is not supplied is
	// filled in from the resolved group.
	for _, name := range []string{"id", "name"} {
		attr, ok := resp.Schema.Attributes[name]
		if !ok {
			t.Fatalf("group data source missing %s", name)
		}
		if !attr.IsOptional() || !attr.IsComputed() {
			t.Errorf("%s should be Optional+Computed, got optional=%v computed=%v",
				name, attr.IsOptional(), attr.IsComputed())
		}
	}
}

func TestGroupLookupByNameResolvesID(t *testing.T) {
	d := newGroupTestDataSource(t, []client.Group{
		{ID: 0, Name: "oneadmin"},
		{ID: 100, Name: "SoftIron Systems"},
		{ID: 101, Name: "users"},
	})

	var diags diag.Diagnostics
	g, ok := d.lookupByName(context.Background(), "SoftIron Systems", &diags)
	if !ok {
		t.Fatalf("lookup failed: %v", diags)
	}
	if g.ID.Int() != 100 {
		t.Errorf("resolved id = %d, want 100", g.ID.Int())
	}
}

// A mistyped group name must fail the plan. If this ever returned (nil, true)
// or an empty result, group_id would silently go null and the VM would land in
// the wrong group with no error anywhere.
func TestGroupLookupUnknownNameIsAnError(t *testing.T) {
	d := newGroupTestDataSource(t, []client.Group{
		{ID: 100, Name: "SoftIron Systems"},
		{ID: 101, Name: "users"},
	})

	var diags diag.Diagnostics
	if _, ok := d.lookupByName(context.Background(), "SoftIron Sytems", &diags); ok {
		t.Fatal("a typo'd group name must not resolve")
	}
	if !diags.HasError() {
		t.Fatal("expected an error diagnostic")
	}
	detail := diags.Errors()[0].Detail()
	// The message must name the groups the account can see, so a typo and a
	// permissions problem are immediately distinguishable.
	if !strings.Contains(detail, `"SoftIron Systems"`) {
		t.Errorf("error should list visible groups, got: %s", detail)
	}
}

func TestGroupLookupDuplicateNameIsAnError(t *testing.T) {
	d := newGroupTestDataSource(t, []client.Group{
		{ID: 100, Name: "duplicate"},
		{ID: 200, Name: "duplicate"},
	})

	var diags diag.Diagnostics
	if _, ok := d.lookupByName(context.Background(), "duplicate", &diags); ok {
		t.Fatal("an ambiguous group name must not resolve")
	}
	if !diags.HasError() {
		t.Fatal("expected an error diagnostic")
	}
	if !strings.Contains(diags.Errors()[0].Detail(), `"id"`) {
		t.Errorf("error should point at the id escape hatch, got: %s", diags.Errors()[0].Detail())
	}
}

func TestGroupLookupNoVisibleGroups(t *testing.T) {
	d := newGroupTestDataSource(t, nil)

	var diags diag.Diagnostics
	if _, ok := d.lookupByName(context.Background(), "anything", &diags); ok {
		t.Fatal("lookup against an empty group list must not resolve")
	}
	if !strings.Contains(diags.Errors()[0].Detail(), "(none)") {
		t.Errorf("empty visibility should be stated explicitly, got: %s", diags.Errors()[0].Detail())
	}
}

// The not-found message has to let an operator work out what went wrong without
// diffing two strings by eye. These run through the data source so what is
// asserted is the text a user would actually read.
func TestGroupLookupNotFoundExplainsTheCause(t *testing.T) {
	groups := []client.Group{
		{ID: 0, Name: "oneadmin"}, {ID: 1, Name: "users"}, {ID: 100, Name: "SoftIron Systems"},
	}

	cases := []struct {
		name     string
		lookup   string
		summary  string
		contains []string
		absent   []string
	}{
		{
			name:     "misspelling suggests the intended name",
			lookup:   "SoftIron Sytems",
			summary:  `No group named "SoftIron Sytems"`,
			contains: []string{`Did you mean "SoftIron Systems"?`},
		},
		{
			name:    "case difference is called out as such",
			lookup:  "softiron systems",
			summary: `No group named "softiron systems"`,
			// Without this, the listed name looks identical to what was asked
			// for and the reader concludes the provider is broken.
			contains: []string{"only in capitalisation", "matched exactly"},
			absent:   []string{"Did you mean"},
		},
		{
			name:     "trailing whitespace is called out as such",
			lookup:   "SoftIron Systems ",
			summary:  `No group named "SoftIron Systems "`,
			contains: []string{"only in surrounding whitespace", "matched exactly"},
			absent:   []string{"Did you mean"},
		},
		{
			name:     "leading whitespace is called out as such",
			lookup:   " SoftIron Systems",
			contains: []string{"only in surrounding whitespace", "matched exactly"},
			absent:   []string{"Did you mean"},
		},
		{
			name:   "an unrelated name gets no invented suggestion",
			lookup: "totally-unrelated-name",
			// A wrong "did you mean" is worse than none: it sends the operator
			// off to check a group that was never involved.
			absent: []string{"Did you mean", "differs from the requested name"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := newGroupTestDataSource(t, groups)
			var diags diag.Diagnostics
			if _, ok := d.lookupByName(context.Background(), tc.lookup, &diags); ok {
				t.Fatal("lookup should not have resolved")
			}
			if !diags.HasError() {
				t.Fatal("expected an error diagnostic")
			}
			gotSummary := diags.Errors()[0].Summary()
			got := diags.Errors()[0].Detail()
			if tc.summary != "" && gotSummary != tc.summary {
				t.Errorf("summary = %q, want %q", gotSummary, tc.summary)
			}
			for _, want := range tc.contains {
				if !strings.Contains(got, want) {
					t.Errorf("detail should contain %q:\n%s", want, got)
				}
			}
			for _, unwanted := range tc.absent {
				if strings.Contains(got, unwanted) {
					t.Errorf("detail should not contain %q:\n%s", unwanted, got)
				}
			}
		})
	}
}

// On a cluster with many groups the raw list buries the answer, so it is capped
// — but the suggestion must survive the truncation to still be useful.
func TestGroupLookupTruncatesButKeepsTheSuggestion(t *testing.T) {
	groups := make([]client.Group, 0, 61)
	for i := 0; i < 60; i++ {
		groups = append(groups, client.Group{Name: fmt.Sprintf("tenant-%02d-workloads", i)})
	}
	// Sorts last alphabetically, so it would fall outside an untruncated head.
	groups = append(groups, client.Group{Name: "zzz-platform-team"})

	d := newGroupTestDataSource(t, groups)
	var diags diag.Diagnostics
	if _, ok := d.lookupByName(context.Background(), "zzz-platform-tem", &diags); ok {
		t.Fatal("lookup should not have resolved")
	}
	got := diags.Errors()[0].Detail()

	if !strings.Contains(got, `Did you mean "zzz-platform-team"?`) {
		t.Errorf("suggestion missing:\n%s", got)
	}
	if !strings.Contains(got, `"zzz-platform-team", "tenant-00-workloads"`) {
		t.Errorf("suggested name should lead the list so truncation cannot drop it:\n%s", got)
	}
	if !strings.Contains(got, "and 46 more") {
		t.Errorf("long list should be capped:\n%s", got)
	}
}

// An ambiguous name must name the IDs that disambiguate it, or the user is told
// to "use an ID" without being told which IDs exist.
func TestGroupLookupDuplicateNameListsTheIDs(t *testing.T) {
	d := newGroupTestDataSource(t, []client.Group{
		{ID: 200, Name: "duplicate"},
		{ID: 100, Name: "duplicate"},
	})

	var diags diag.Diagnostics
	if _, ok := d.lookupByName(context.Background(), "duplicate", &diags); ok {
		t.Fatal("an ambiguous group name must not resolve")
	}
	detail := diags.Errors()[0].Detail()
	for _, want := range []string{"2 groups", `duplicate (ID: 100)`, `duplicate (ID: 200)`} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail should contain %q:\n%s", want, detail)
		}
	}
}
