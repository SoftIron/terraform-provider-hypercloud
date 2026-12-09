package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	provschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestStringWithEnv(t *testing.T) {
	t.Setenv("HYPERCLOUD_TEST_STR", "from-env")

	// Explicit value wins over env.
	if got := stringWithEnv(types.StringValue("explicit"), "HYPERCLOUD_TEST_STR"); got != "explicit" {
		t.Errorf("explicit value should win, got %q", got)
	}
	// Null falls back to env.
	if got := stringWithEnv(types.StringNull(), "HYPERCLOUD_TEST_STR"); got != "from-env" {
		t.Errorf("null should fall back to env, got %q", got)
	}
	// Empty string falls back to env.
	if got := stringWithEnv(types.StringValue(""), "HYPERCLOUD_TEST_STR"); got != "from-env" {
		t.Errorf("empty should fall back to env, got %q", got)
	}
	// Missing env -> empty.
	if got := stringWithEnv(types.StringNull(), "HYPERCLOUD_TEST_MISSING"); got != "" {
		t.Errorf("missing env should be empty, got %q", got)
	}
}

func TestBoolWithEnv(t *testing.T) {
	t.Setenv("HYPERCLOUD_TEST_BOOL", "true")

	if got, err := boolWithEnv(types.BoolValue(false), "HYPERCLOUD_TEST_BOOL"); err != nil || got != false {
		t.Errorf("explicit false should win over env, got %v", got)
	}
	if got, err := boolWithEnv(types.BoolNull(), "HYPERCLOUD_TEST_BOOL"); err != nil || got != true {
		t.Errorf("null should read env true, got %v", got)
	}
	if got, err := boolWithEnv(types.BoolNull(), "HYPERCLOUD_TEST_MISSING_BOOL"); err != nil || got != false {
		t.Errorf("missing env should default false, got %v", got)
	}
}

func TestBoolWithEnvRejectsInvalidEnv(t *testing.T) {
	t.Setenv("HYPERCLOUD_TEST_BOOL_INVALID", "ture")
	if _, err := boolWithEnv(types.BoolNull(), "HYPERCLOUD_TEST_BOOL_INVALID"); err == nil {
		t.Fatal("expected invalid boolean env value to return an error")
	}
}

func TestProviderMetadata(t *testing.T) {
	p := New("test")()
	var resp provider.MetadataResponse
	p.Metadata(context.Background(), provider.MetadataRequest{}, &resp)
	if resp.TypeName != "hypercloud" {
		t.Errorf("TypeName = %q, want hypercloud", resp.TypeName)
	}
	if resp.Version != "test" {
		t.Errorf("Version = %q, want test", resp.Version)
	}
}

func TestProviderSchemaValid(t *testing.T) {
	p := New("test")()
	var resp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("provider schema has errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.Schema.Attributes["endpoint"]; !ok {
		t.Error("provider schema missing endpoint attribute")
	}
	// password must be sensitive.
	pw, ok := resp.Schema.Attributes["password"].(provschema.StringAttribute)
	if !ok || !pw.Sensitive {
		t.Error("password attribute must be sensitive")
	}
}

func TestDataSourceSchemasValid(t *testing.T) {
	p := New("test")()
	for _, factory := range p.DataSources(context.Background()) {
		ds := factory()
		var resp datasource.SchemaResponse
		ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("data source schema errors: %v", resp.Diagnostics)
		}
	}
}

func TestResourceSchemasValid(t *testing.T) {
	p := New("test")()
	for _, factory := range p.Resources(context.Background()) {
		r := factory()
		var resp resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("resource schema errors: %v", resp.Diagnostics)
		}
	}
}

func TestVMResourceSchemaHasExpectedAttrs(t *testing.T) {
	r := NewVMResource()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("vm resource schema errors: %v", resp.Diagnostics)
	}
	for _, attr := range []string{"template_id", "desired_power_state", "group_id", "permissions", "nics", "group_name"} {
		if _, ok := resp.Schema.Attributes[attr]; !ok {
			t.Errorf("vm resource missing %s", attr)
		}
	}
	for _, block := range []string{"network", "disk"} {
		if _, ok := resp.Schema.Blocks[block]; !ok {
			t.Errorf("vm resource missing %s block", block)
		}
	}
}

func TestVMResourceInPlaceUpdatableAttrs(t *testing.T) {
	r := NewVMResource()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)

	// group_id and permissions are applied through their own endpoints after
	// create, so they must not carry a RequiresReplace plan modifier.
	if got := len(resp.Schema.Attributes["group_id"].(schema.Int64Attribute).PlanModifiers); got != 0 {
		t.Errorf("group_id should have no plan modifiers, got %d", got)
	}
	if got := len(resp.Schema.Attributes["permissions"].(schema.StringAttribute).PlanModifiers); got != 0 {
		t.Errorf("permissions should have no plan modifiers, got %d", got)
	}
}

func TestNetworksDataSourceExposesTemplateJSON(t *testing.T) {
	ds := NewNetworksDataSource()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("networks schema errors: %v", resp.Diagnostics)
	}
	nested, ok := resp.Schema.Attributes["networks"].(dsschema.ListNestedAttribute)
	if !ok {
		t.Fatal("networks attribute is not a list of nested objects")
	}
	if _, ok := nested.NestedObject.Attributes["template_json"]; !ok {
		t.Error("networks data source missing template_json")
	}
}

func TestComposeNamedTemplate(t *testing.T) {
	got := composeNamedTemplate("web", "VN_MAD = \"bridge\"")
	want := "NAME = \"web\"\nVN_MAD = \"bridge\"\n"
	if got != want {
		t.Errorf("composeNamedTemplate = %q, want %q", got, want)
	}
	// Empty body yields just the NAME line.
	if got := composeNamedTemplate("x", ""); got != "NAME = \"x\"\n" {
		t.Errorf("empty body wrong: %q", got)
	}
	// Embedded quotes in the name are escaped.
	if got := composeNamedTemplate(`a"b`, ""); got != "NAME = \"a\\\"b\"\n" {
		t.Errorf("name not escaped: %q", got)
	}
}

// compile-time interface checks.
var (
	_ provider.Provider     = New("")()
	_ resource.Resource     = NewVMResource()
	_ datasource.DataSource = NewSystemVersionDataSource()
)
