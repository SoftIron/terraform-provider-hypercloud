package provider

// Lifecycle diagnostics, exercised by driving the real resource methods against
// a mock Manifold API. Asserting on apiErrorText alone would not catch a call
// site that forgot to use it, or one that passed the wrong object reference —
// which is exactly how a provider drifts back to "Unable to read resource".

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// route matches a request by method and path suffix, and is what a test uses to
// make one specific API call fail while the rest of the lifecycle succeeds.
type route struct {
	method string
	suffix string
	status int
	body   string
}

// newMockAPI serves login plus the given routes; anything unmatched returns an
// empty 200 object, which is enough for the happy paths a test does not care
// about.
func newMockAPI(t *testing.T, routes ...route) *client.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			_ = json.NewEncoder(w).Encode(client.LoginResponse{Token: "test-token"})
			return
		}
		for _, rt := range routes {
			if r.Method == rt.method && strings.HasSuffix(r.URL.Path, rt.suffix) {
				w.WriteHeader(rt.status)
				_, _ = w.Write([]byte(rt.body))
				return
			}
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c, err := client.New(client.Config{Endpoint: srv.URL, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// networkSchema is the network resource schema, needed to build states and
// plans the way the framework does.
func networkSchema(t *testing.T) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	(&networkResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("network schema: %v", resp.Diagnostics)
	}
	return resp.Schema
}

// nullTimeouts is the value a configuration with no timeouts block produces.
func nullTimeouts(t *testing.T, s rschema.Schema) timeouts.Value {
	t.Helper()
	block, ok := s.Blocks["timeouts"]
	if !ok {
		t.Fatal("schema has no timeouts block")
	}
	objType, ok := block.Type().(attr.TypeWithAttributeTypes)
	if !ok {
		t.Fatalf("timeouts block type %T does not expose attribute types", block.Type())
	}
	return timeouts.Value{Object: types.ObjectNull(objType.AttributeTypes())}
}

// networkState builds a tfsdk.State holding a network resource, so Read, Update
// and Delete can be called the way the framework calls them.
func networkState(t *testing.T, id, name string) tfsdk.State {
	t.Helper()
	schema := networkSchema(t)

	state := tfsdk.State{Schema: schema}
	model := networkResourceModel{
		ID:           types.StringValue(id),
		Name:         types.StringValue(name),
		ClusterID:    types.Int64Value(0),
		Template:     types.StringNull(),
		State:        types.StringNull(),
		Bridge:       types.StringNull(),
		VLANID:       types.StringNull(),
		UsedLeases:   types.Int64Value(0),
		TemplateJSON: types.StringNull(),
		Timeouts:     nullTimeouts(t, schema),
	}
	if diags := state.Set(context.Background(), &model); diags.HasError() {
		t.Fatalf("building state: %v", diags)
	}
	return state
}

// networkPlan is networkState as a plan, for driving Update.
func networkPlan(t *testing.T, id, name string) tfsdk.Plan {
	t.Helper()
	state := networkState(t, id, name)
	return tfsdk.Plan{Raw: state.Raw, Schema: state.Schema}
}

// --- Read: object deleted outside Terraform ----------------------------------

// A resource that has vanished is not an error: Terraform removes it from state
// and plans to recreate it. Turning that into a diagnostic would break every
// apply that follows an out-of-band deletion.
func TestReadOfExternallyDeletedNetworkRemovesItFromState(t *testing.T) {
	r := &networkResource{client: newMockAPI(t,
		route{http.MethodGet, "/network/42", 404, `{"error":"not found"}`})}

	resp := resource.ReadResponse{State: networkState(t, "42", "frontend")}
	r.Read(context.Background(), resource.ReadRequest{State: networkState(t, "42", "frontend")}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("an externally deleted network must not error: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("an externally deleted network should be removed from state")
	}
}

// A 403 during Read is a different problem entirely and must not be mistaken
// for a deletion — silently dropping the resource would make Terraform plan to
// recreate infrastructure that still exists.
func TestReadWithoutPermissionIsAnErrorNotADeletion(t *testing.T) {
	r := &networkResource{client: newMockAPI(t,
		route{http.MethodGet, "/network/42", 403, `{"error":"not authorized"}`})}

	resp := resource.ReadResponse{State: networkState(t, "42", "frontend")}
	r.Read(context.Background(), resource.ReadRequest{State: networkState(t, "42", "frontend")}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("a permission failure during read must be an error")
	}
	summary := resp.Diagnostics.Errors()[0].Summary()
	mustContain(t, "summary", summary, "Permission denied", `network "frontend"`)
	if resp.State.Raw.IsNull() {
		t.Error("a permission failure must not drop the resource from state")
	}
}

// --- Delete: blocked by a dependency -----------------------------------------

func TestDeleteBlockedByDependencyNamesTheNetwork(t *testing.T) {
	r := &networkResource{client: newMockAPI(t,
		route{http.MethodDelete, "/network/42", 409,
			`{"error":"cannot delete network","details":["network is still attached to VM web-01"]}`})}

	var resp resource.DeleteResponse
	resp.State = networkState(t, "42", "app-network")
	r.Delete(context.Background(), resource.DeleteRequest{State: networkState(t, "42", "app-network")}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("a blocked delete must error")
	}
	summary := resp.Diagnostics.Errors()[0].Summary()
	detail := resp.Diagnostics.Errors()[0].Detail()

	if summary != `Unable to delete network "app-network"` {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail,
		"something still depends on it",
		"network is still attached to VM web-01",
		"Remove the dependency first")
}

// Deleting something already gone is what the destroy wanted, so it must
// succeed rather than reporting a 404 the user cannot act on.
func TestDeleteOfAlreadyDeletedNetworkSucceeds(t *testing.T) {
	r := &networkResource{client: newMockAPI(t,
		route{http.MethodDelete, "/network/42", 404, `{"error":"not found"}`})}

	var resp resource.DeleteResponse
	resp.State = networkState(t, "42", "frontend")
	r.Delete(context.Background(), resource.DeleteRequest{State: networkState(t, "42", "frontend")}, &resp)

	if resp.Diagnostics.HasError() {
		t.Errorf("deleting an already-absent network must succeed: %v", resp.Diagnostics)
	}
}

// --- Update ------------------------------------------------------------------

// A rename that fails must say which name it was trying to set, or the user
// cannot tell which of several changes in the plan was rejected.
func TestRenameFailureNamesBothNames(t *testing.T) {
	r := &networkResource{client: newMockAPI(t,
		route{http.MethodPatch, "/network/42/name", 400,
			`{"error":"name already in use"}`})}

	var resp resource.UpdateResponse
	resp.State = networkState(t, "42", "frontend")
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  networkPlan(t, "42", "frontend-v2"),
		State: networkState(t, "42", "frontend"),
	}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("a failed rename must error")
	}
	// The object sits between the verb and the qualifier, so the phrase reads as
	// a sentence rather than as "renaming to X network Y".
	summary := resp.Diagnostics.Errors()[0].Summary()
	mustContain(t, "summary", summary, `renaming network "frontend" (ID 42) to "frontend-v2"`)
	mustContain(t, "detail", resp.Diagnostics.Errors()[0].Detail(), "name already in use")
}

// --- Import ------------------------------------------------------------------

func TestImportRejectsNonNumericIDsWithAnExample(t *testing.T) {
	cases := []struct {
		resourceName string
		importer     func() resource.ResourceWithImportState
		wantExample  string
	}{
		{"hypercloud_vm", func() resource.ResourceWithImportState { return &vmResource{} },
			"terraform import hypercloud_vm.example 482"},
		{"hypercloud_network", func() resource.ResourceWithImportState { return &networkResource{} },
			"terraform import hypercloud_network.example 482"},
		{"hypercloud_image", func() resource.ResourceWithImportState { return &imageResource{} },
			"terraform import hypercloud_image.example 482"},
		{"hypercloud_security_group", func() resource.ResourceWithImportState { return &securityGroupResource{} },
			"terraform import hypercloud_security_group.example 482"},
	}

	for _, tc := range cases {
		t.Run(tc.resourceName, func(t *testing.T) {
			var resp resource.ImportStateResponse
			tc.importer().ImportState(context.Background(),
				resource.ImportStateRequest{ID: "web-01"}, &resp)

			if !resp.Diagnostics.HasError() {
				t.Fatal("a non-numeric import ID must be rejected")
			}
			summary := resp.Diagnostics.Errors()[0].Summary()
			detail := resp.Diagnostics.Errors()[0].Detail()

			mustContain(t, "summary", summary, `import ID "web-01"`)
			mustContain(t, "detail", detail, tc.wantExample)
			// Go's parser vocabulary is not the user's.
			mustNotContain(t, "detail", detail, "strconv", "invalid syntax")
		})
	}
}

// --- Provider configuration --------------------------------------------------

func TestProviderConfigurationDiagnostics(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		username string
		password string
		timeout  string
		summary  string
		detail   []string
	}{
		{
			name:     "missing endpoint",
			username: "u", password: "p",
			summary: "No HyperCloud API endpoint configured",
			detail:  []string{"HYPERCLOUD_ENDPOINT", "https://hypercloud.example.com"},
		},
		{
			name:     "missing username",
			endpoint: "https://hypercloud.example.com", password: "p",
			summary: "No HyperCloud username configured",
			detail:  []string{"HYPERCLOUD_USERNAME"},
		},
		{
			name:     "missing password",
			endpoint: "https://hypercloud.example.com", username: "u",
			summary: "No HyperCloud password configured",
			detail:  []string{"HYPERCLOUD_PASSWORD", "not end up in a configuration file"},
		},
		{
			name:     "malformed endpoint",
			endpoint: "ftp://hypercloud.example.com", username: "u", password: "p",
			summary: "Invalid HyperCloud API endpoint",
			detail:  []string{"http or https", "Do not include the /manifold-api path"},
		},
		{
			name:     "endpoint with embedded credentials",
			endpoint: "https://admin:tr0ub4dor@hypercloud.example.com", username: "u", password: "p",
			summary: "Invalid HyperCloud API endpoint",
			detail:  []string{"must not embed credentials"},
		},
		{
			name:     "unparseable timeout",
			endpoint: "https://hypercloud.example.com", username: "u", password: "p",
			timeout: "30",
			summary: `Invalid provider timeout "30"`,
			detail:  []string{"Go duration string", "A bare number is not accepted", "not the time Terraform will wait for a VM"},
		},
		{
			name:     "non-positive timeout",
			endpoint: "https://hypercloud.example.com", username: "u", password: "p",
			timeout: "0s",
			summary: `Provider timeout "0s" is not a positive duration`,
			detail:  []string{"must be greater than zero"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := configureProviderForTest(t, tc.endpoint, tc.username, tc.password, tc.timeout)
			if !diags.HasError() {
				t.Fatal("expected a configuration error")
			}

			var found bool
			for _, d := range diags.Errors() {
				if d.Summary() != tc.summary {
					continue
				}
				found = true
				mustContain(t, "detail", d.Detail(), tc.detail...)
			}
			if !found {
				t.Errorf("no diagnostic with summary %q; got %v", tc.summary, summaries(diags))
			}
		})
	}
}

// The password must never be echoed back, whatever else the endpoint contained.
func TestProviderConfigurationNeverEchoesTheCredential(t *testing.T) {
	const secret = "fake-credential-in-endpoint"
	diags := configureProviderForTest(t,
		"https://admin:"+secret+"@hypercloud.example.com", "u", secret, "")

	for _, d := range diags.Errors() {
		if strings.Contains(d.Summary()+d.Detail(), secret) {
			t.Errorf("credential leaked into a configuration diagnostic:\n%s\n%s",
				d.Summary(), d.Detail())
		}
	}
}

// summaries lists the summaries a configuration produced, so a failed
// expectation shows what was actually reported.
func summaries(diags diag.Diagnostics) []string {
	out := make([]string, 0, len(diags.Errors()))
	for _, d := range diags.Errors() {
		out = append(out, d.Summary())
	}
	return out
}

// --- Input validation --------------------------------------------------------

// Every validation rule added during the diagnostic pass is asserted on its
// rendered text, not merely on the fact that it fired.
func TestNameValidatorsExplainTheProblem(t *testing.T) {
	cases := []struct {
		name    string
		kind    string
		value   string
		summary string
		detail  []string
	}{
		{
			name: "empty name", kind: "VM", value: "",
			summary: "The VM name is empty",
			detail:  []string{"must have a name", "variable or an interpolation"},
		},
		{
			name: "whitespace-only name", kind: "network", value: "   ",
			summary: "The network name is only whitespace",
			detail:  []string{"nothing but whitespace", "matches names exactly and does not trim them"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateString(t, nonBlankName(tc.kind), tc.value)
			if !diags.HasError() {
				t.Fatal("expected a validation error")
			}
			if got := diags.Errors()[0].Summary(); got != tc.summary {
				t.Errorf("summary = %q, want %q", got, tc.summary)
			}
			mustContain(t, "detail", diags.Errors()[0].Detail(), tc.detail...)
		})
	}
}

func TestNameValidatorAcceptsRealNames(t *testing.T) {
	for _, name := range []string{"web-01", "SoftIron Systems", " padded-but-real", "café"} {
		if diags := validateString(t, nonBlankName("VM"), name); diags.HasError() {
			t.Errorf("name %q should be accepted: %v", name, diags)
		}
	}
}

// cpu and vcpu are different settings that users routinely conflate, so the
// message for an unusable cpu says which is which.
func TestCPUShareValidator(t *testing.T) {
	for _, value := range []float64{0, -1, -0.5} {
		diags := validateFloat64(t, positiveCPUShare(), value)
		if !diags.HasError() {
			t.Fatalf("cpu = %v should be rejected", value)
		}
		mustContain(t, "detail", diags.Errors()[0].Detail(),
			"share of a physical CPU core", "use vcpu instead")
		mustContain(t, "summary", diags.Errors()[0].Summary(), fmt.Sprintf("%g", value))
	}

	for _, value := range []float64{0.1, 0.5, 1, 8} {
		if diags := validateFloat64(t, positiveCPUShare(), value); diags.HasError() {
			t.Errorf("cpu = %v should be accepted: %v", value, diags)
		}
	}
}

// A bad regex must explain the RE2 restrictions and Terraform's own escaping,
// which together account for essentially every name_regex that fails to compile.
func TestNameRegexValidationExplainsRE2(t *testing.T) {
	var diags diag.Diagnostics
	_, ok := compileNameFilter(types.StringNull(), types.StringValue("(unclosed"), &diags)
	if ok || !diags.HasError() {
		t.Fatal("an invalid regex must be rejected")
	}
	mustContain(t, "summary", diags.Errors()[0].Summary(), `Invalid name_regex "(unclosed"`)
	mustContain(t, "detail", diags.Errors()[0].Detail(),
		"valid RE2 regular expression", "backreferences or lookahead")
}
