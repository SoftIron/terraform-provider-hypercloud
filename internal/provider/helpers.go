package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// pathRoot is a thin alias to keep configuration code terse.
func pathRoot(name string) path.Path { return path.Root(name) }

// clientFromProviderData extracts the configured *client.Client from the opaque
// ProviderData passed to a resource/data source Configure call. It tolerates a
// nil ProviderData (which occurs during early framework validation phases).
func clientFromProviderData(pd any, diags *diag.Diagnostics) *client.Client {
	if pd == nil {
		return nil
	}
	data, ok := pd.(*providerData)
	if !ok {
		// Genuinely a provider bug: nothing the user configured can cause this,
		// so the message says so instead of suggesting a fix they cannot make.
		diags.AddError(
			"Internal provider error: unexpected provider data type",
			join(
				fmt.Sprintf("The provider passed %T where a HyperCloud client was expected. This is "+
					"a bug in the provider, not a problem with your configuration.", pd),
				"Please report it, including the provider version and the resource or data source "+
					"that produced this message.",
			),
		)
		return nil
	}
	return data.Client
}

// nameFilterModel is the common set of client-side filtering inputs shared by
// the collection data sources.
type nameFilterModel struct {
	exactName string
	regex     *regexp.Regexp
}

// compileNameFilter builds a reusable filter from optional name / name_regex
// inputs, recording any regex-compilation error in diags.
func compileNameFilter(name, nameRegex types.String, diags *diag.Diagnostics) (nameFilterModel, bool) {
	var f nameFilterModel
	if !name.IsNull() && !name.IsUnknown() {
		f.exactName = name.ValueString()
	}
	if !nameRegex.IsNull() && !nameRegex.IsUnknown() && nameRegex.ValueString() != "" {
		re, err := regexp.Compile(nameRegex.ValueString())
		if err != nil {
			diags.AddAttributeError(pathRoot("name_regex"),
				fmt.Sprintf("Invalid name_regex %q", nameRegex.ValueString()),
				join(
					"name_regex must be a valid RE2 regular expression, and this one does not "+
						"compile.",
					"RE2 does not support backreferences or lookahead/lookbehind. Note also that "+
						"Terraform strings process backslash escapes, so a literal dot is "+
						"\"\\\\.\" — or use a single-quoted heredoc to avoid the double escaping.",
					underlying("Regex error", err),
				))
			return f, false
		}
		f.regex = re
	}
	return f, true
}

// matches reports whether a resource name passes the filter.
func (f nameFilterModel) matches(name string) bool {
	if f.exactName != "" && name != f.exactName {
		return false
	}
	if f.regex != nil && !f.regex.MatchString(name) {
		return false
	}
	return true
}

// templateJSON renders a free-form HyperCloud template map as a stable JSON
// string for exposure as a computed attribute. Returns a null string on error
// or when the template is empty.
func templateJSON(t client.Template) types.String {
	if len(t) == 0 {
		return types.StringNull()
	}
	b, err := json.Marshal(t)
	if err != nil {
		return types.StringNull()
	}
	return types.StringValue(string(b))
}

// composeNamedTemplate prepends a NAME assignment to a free-form template body,
// which the create/update endpoints expect. A trailing newline separates the
// generated NAME line from the user-supplied body.
func composeNamedTemplate(name, body string) string {
	out := fmt.Sprintf("NAME = \"%s\"\n", strings.ReplaceAll(name, "\"", "\\\""))
	if b := strings.TrimSpace(body); b != "" {
		out += b
		if !strings.HasSuffix(b, "\n") {
			out += "\n"
		}
	}
	return out
}

// templateInt extracts an integer value from a free-form HyperCloud template
// map. The API renders numbers as JSON numbers or quoted strings; both forms
// are accepted.
func templateInt(t client.Template, key string) (int64, bool) {
	v, ok := t[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

// intSliceToValues converts a []int to a Terraform list of int64 values.
func intSliceToValues(in []int) []types.Int64 {
	out := make([]types.Int64, len(in))
	for i, v := range in {
		out[i] = types.Int64Value(int64(v))
	}
	return out
}
