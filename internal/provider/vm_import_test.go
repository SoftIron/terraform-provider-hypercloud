package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// TestApplyInstanceRecoversImportDefaults covers the post-import state: an
// imported VM has null template_id / hold / disk_copy / terminate_hard, which
// (being Required-or-defaulted RequiresReplace attributes) previously caused
// the first plan after import to propose replacing the VM.
func TestApplyInstanceRecoversImportDefaults(t *testing.T) {
	inst := &client.Instance{
		Name: "imported-vm",
		Template: client.Template{
			"TEMPLATE_ID": "42",
		},
	}

	m := &vmResourceModel{
		ID:                types.StringValue("7"),
		TemplateID:        types.Int64Null(),
		Hold:              types.BoolNull(),
		DiskCopy:          types.BoolNull(),
		TerminateHard:     types.BoolNull(),
		DesiredPowerState: types.StringNull(),
	}
	if diags := m.applyInstance(context.Background(), inst); diags.HasError() {
		t.Fatalf("applyInstance diags: %v", diags)
	}

	if m.TemplateID.ValueInt64() != 42 {
		t.Errorf("template_id = %v, want 42 (recovered from TEMPLATE_ID)", m.TemplateID)
	}
	if m.Hold.IsNull() || m.Hold.ValueBool() {
		t.Errorf("hold = %v, want false backfilled", m.Hold)
	}
	if m.DiskCopy.IsNull() || m.DiskCopy.ValueBool() {
		t.Errorf("disk_copy = %v, want false backfilled", m.DiskCopy)
	}
	if m.TerminateHard.IsNull() || m.TerminateHard.ValueBool() {
		t.Errorf("terminate_hard = %v, want false backfilled", m.TerminateHard)
	}
}

// TestApplyInstanceKeepsExistingValues ensures normal (non-import) refreshes
// never overwrite user-configured inputs.
func TestApplyInstanceKeepsExistingValues(t *testing.T) {
	inst := &client.Instance{
		Name: "vm",
		Template: client.Template{
			"TEMPLATE_ID": float64(99),
		},
	}
	m := &vmResourceModel{
		ID:            types.StringValue("7"),
		TemplateID:    types.Int64Value(42),
		Hold:          types.BoolValue(true),
		DiskCopy:      types.BoolValue(true),
		TerminateHard: types.BoolValue(true),
	}
	if diags := m.applyInstance(context.Background(), inst); diags.HasError() {
		t.Fatalf("applyInstance diags: %v", diags)
	}
	if m.TemplateID.ValueInt64() != 42 {
		t.Errorf("template_id overwritten to %v; state value must win", m.TemplateID)
	}
	if !m.Hold.ValueBool() || !m.DiskCopy.ValueBool() || !m.TerminateHard.ValueBool() {
		t.Error("existing boolean values must not be overwritten")
	}
}

func TestTemplateInt(t *testing.T) {
	tpl := client.Template{
		"A": "12",
		"B": float64(7),
		"C": "not-a-number",
		"D": []any{"1"},
	}
	if v, ok := templateInt(tpl, "A"); !ok || v != 12 {
		t.Errorf("A = %d,%v want 12,true", v, ok)
	}
	if v, ok := templateInt(tpl, "B"); !ok || v != 7 {
		t.Errorf("B = %d,%v want 7,true", v, ok)
	}
	if _, ok := templateInt(tpl, "C"); ok {
		t.Error("C should not parse")
	}
	if _, ok := templateInt(tpl, "D"); ok {
		t.Error("D should not parse")
	}
	if _, ok := templateInt(tpl, "missing"); ok {
		t.Error("missing key should not parse")
	}
}
