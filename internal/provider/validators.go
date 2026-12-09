package provider

// Provider-side validators for rules that are invariant — true of HyperCloud
// regardless of how a particular cluster is configured. Anything that a cluster
// administrator could change (quotas, allowed VM sizes, datastore policy)
// deliberately stays server-side, so HyperCloud remains the authority on its own
// policy and the provider does not go stale.
//
// The value of catching these locally is not that the apply fails either way; it
// is that it fails at plan time, against the attribute, with a message that
// names the value.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// nonBlankNameValidator rejects a name that is empty or only whitespace.
//
// HyperCloud will reject these too, but only after Terraform has already made a
// create request, and its error does not say which attribute was at fault. A
// whitespace-only name is worth naming specifically: it is invisible in the
// configuration and usually comes from an interpolation that produced nothing.
type nonBlankNameValidator struct {
	// kind is the infrastructure noun for the object being named.
	kind string
}

// nonBlankName builds the validator for a named object's `name` attribute.
func nonBlankName(kind string) validator.String { return nonBlankNameValidator{kind: kind} }

func (v nonBlankNameValidator) Description(context.Context) string {
	return "must not be empty or only whitespace"
}

func (v nonBlankNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonBlankNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if strings.TrimSpace(value) != "" {
		return
	}

	if value == "" {
		resp.Diagnostics.AddAttributeError(req.Path,
			fmt.Sprintf("The %s name is empty", v.kind),
			join(
				fmt.Sprintf("Every HyperCloud %s must have a name, and this one is set to the empty "+
					"string.", v.kind),
				"If the name comes from a variable or an interpolation, that expression produced "+
					"nothing.",
			))
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path,
		fmt.Sprintf("The %s name is only whitespace", v.kind),
		join(
			fmt.Sprintf("The name %q contains nothing but whitespace, so the %s would have no "+
				"usable name.", value, v.kind),
			"HyperCloud matches names exactly and does not trim them, so leading and trailing "+
				"whitespace is significant here — and a name made entirely of it cannot be looked "+
				"up again.",
		))
}

// positiveShareValidator rejects a non-positive CPU share.
//
// A share of zero or less is not a small allocation, it is a meaningless one:
// the VM would be entitled to no physical CPU at all. HyperCloud's own rules
// about how large a share may be are left to HyperCloud.
type positiveShareValidator struct{}

// positiveCPUShare builds the validator for the `cpu` attribute.
func positiveCPUShare() validator.Float64 { return positiveShareValidator{} }

func (positiveShareValidator) Description(context.Context) string {
	return "must be greater than zero"
}

func (v positiveShareValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (positiveShareValidator) ValidateFloat64(_ context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueFloat64()
	if value > 0 {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path,
		fmt.Sprintf("CPU share %g is not usable", value),
		join(
			"cpu is the share of a physical CPU core the VM is entitled to, so it must be greater "+
				"than zero. A VM with a share of zero or less could never be scheduled.",
			"Typical values are fractions of a core (0.5) or whole cores (1, 2). To set the number "+
				"of virtual CPUs the guest sees, use vcpu instead — cpu and vcpu are different "+
				"settings and are often set together, for example cpu = 0.5 with vcpu = 2.",
		))
}
