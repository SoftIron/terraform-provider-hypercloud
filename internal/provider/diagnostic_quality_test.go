package provider

// A guard against the provider drifting back to diagnostics that are accurate
// but useless. These tests read the provider's own source, so a new call site
// that pipes a raw error into a diagnostic, or names it "Operation failed",
// fails the build rather than being discovered by a user six months later.
//
// None of these rules is a law of nature. If a genuinely good diagnostic ever
// trips one, the right response is to widen the rule deliberately — not to
// reword the diagnostic to slip past it.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// diagnosticMethods are the framework calls that put text in front of a user.
var diagnosticMethods = map[string]bool{
	"AddError":            true,
	"AddWarning":          true,
	"AddAttributeError":   true,
	"AddAttributeWarning": true,
}

// providerSourceFiles returns the non-test Go files of the provider package.
func providerSourceFiles(t *testing.T) map[string]*ast.File {
	t.Helper()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading package directory: %v", err)
	}

	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		files[name] = f
	}
	if len(files) == 0 {
		t.Fatal("no provider source files found")
	}
	return files
}

// diagnosticCall is one AddError/AddWarning call found in the source.
type diagnosticCall struct {
	file   string
	line   int
	method string
	args   []ast.Expr
}

func findDiagnosticCalls(t *testing.T) []diagnosticCall {
	t.Helper()

	var calls []diagnosticCall
	for name, f := range providerSourceFiles(t) {
		fileName := name
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !diagnosticMethods[sel.Sel.Name] {
				return true
			}
			calls = append(calls, diagnosticCall{
				file:   fileName,
				line:   int(call.Pos()),
				method: sel.Sel.Name,
				args:   call.Args,
			})
			return true
		})
	}
	return calls
}

// detailArg returns the detail expression: the last argument, since
// AddAttributeError takes a leading path and AddError does not.
func (c diagnosticCall) detailArg() ast.Expr {
	if len(c.args) == 0 {
		return nil
	}
	return c.args[len(c.args)-1]
}

func (c diagnosticCall) summaryArg() ast.Expr {
	if len(c.args) < 2 {
		return nil
	}
	return c.args[len(c.args)-2]
}

// isBareErrorCall reports whether an expression is just `something.Error()`,
// which is the shape that produces a diagnostic saying only what the transport
// layer happened to write.
func isBareErrorCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Error"
}

// A diagnostic whose entire detail is err.Error() tells the user whatever the
// HTTP layer wrote and nothing about what the provider was doing or what to do
// next. That is the specific defect this review set out to remove, so it is
// worth preventing structurally.
func TestNoDiagnosticDetailIsARawError(t *testing.T) {
	for _, call := range findDiagnosticCalls(t) {
		detail := call.detailArg()
		if detail == nil {
			continue
		}
		if isBareErrorCall(detail) {
			t.Errorf("%s: %s passes a bare .Error() as the detail. "+
				"Route it through apiError/apiErrorText, or wrap it with underlying() "+
				"after an explanation.", call.file, call.method)
		}
	}
}

// The summary is the line Terraform prints in bold. A raw error there is worse
// than in the detail, because it is what the user reads first.
func TestNoDiagnosticSummaryIsARawError(t *testing.T) {
	for _, call := range findDiagnosticCalls(t) {
		if s := call.summaryArg(); s != nil && isBareErrorCall(s) {
			t.Errorf("%s: %s uses a bare .Error() as the summary", call.file, call.method)
		}
	}
}

// genericSummaries are phrases that describe that something failed without
// saying what or why. They are not banned outright — a genuinely unknown
// failure may need one — but a summary consisting of nothing else is a
// diagnostic that has given up.
var genericSummaries = []string{
	"api request failed",
	"operation failed",
	"resource error",
	"unexpected error",
	"request unsuccessful",
	"unable to process request",
	"an error occurred",
	"error",
	"failed",
	"unable to read data source",
	"provider not configured",
	"invalid import id",
	"unable to read resource",
}

// stringLiteral extracts a compile-time-constant string from an expression,
// following simple concatenations. It gives up on anything dynamic, which is
// fine: the point is to catch the hard-coded useless cases.
func stringLiteral(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		left, okL := stringLiteral(v.X)
		right, okR := stringLiteral(v.Y)
		if !okL || !okR {
			return "", false
		}
		return left + right, true
	}
	return "", false
}

func TestNoDiagnosticSummaryIsPurelyGeneric(t *testing.T) {
	for _, call := range findDiagnosticCalls(t) {
		summary := call.summaryArg()
		if summary == nil {
			continue
		}
		text, ok := stringLiteral(summary)
		if !ok {
			// A computed summary (fmt.Sprintf with a name in it) is exactly
			// what this rule wants, so there is nothing to check.
			continue
		}

		normalised := strings.ToLower(strings.TrimSpace(strings.TrimRight(text, ".")))
		for _, generic := range genericSummaries {
			if normalised == generic {
				t.Errorf("%s: summary %q says only that something failed. "+
					"Name the object and the operation, e.g. "+
					`"No network \"frontend\" exists".`, call.file, text)
			}
		}
	}
}

// A summary that names neither an operation nor an object leaves the user to
// guess which of the twenty resources in their configuration produced it.
func TestDiagnosticSummariesCarryContext(t *testing.T) {
	// Words that indicate the summary says something about infrastructure or
	// about what the provider was doing.
	contextWords := []string{
		"hypercloud", "network", "vm", "image", "security group", "group",
		"cluster", "template", "datastore", "endpoint", "username", "password",
		"timeout", "credential", "certificate", "permission", "import", "state",
		"provider", "name", "cpu", "rate limiting", "authentication",
	}

	for _, call := range findDiagnosticCalls(t) {
		summary := call.summaryArg()
		if summary == nil {
			continue
		}
		text, ok := stringLiteral(summary)
		if !ok {
			continue
		}

		lower := strings.ToLower(text)
		var carries bool
		for _, w := range contextWords {
			if strings.Contains(lower, w) {
				carries = true
				break
			}
		}
		if !carries {
			t.Errorf("%s: summary %q names neither an operation nor a piece of "+
				"infrastructure", call.file, text)
		}
	}
}

// frameworkJargon is Terraform-plugin vocabulary that means nothing to an
// infrastructure engineer. It is allowed where the condition genuinely concerns
// Terraform internals; it is not allowed as the way a routine failure is
// described.
var frameworkJargon = []string{
	"plan modifier",
	"schema path",
	"terraform plugin framework",
	"response diagnostic",
	"attribute path",
	"flatten",
	"unmarshal",
	"nil pointer",
	"crud operation",
	"tfsdk",
	"planmodifier",
	"types.string",
	"attr.value",
}

// Diagnostics must speak about infrastructure, not about the machinery that
// happens to implement the provider.
func TestDiagnosticTextAvoidsFrameworkJargon(t *testing.T) {
	for _, call := range findDiagnosticCalls(t) {
		for _, arg := range call.args {
			text, ok := stringLiteral(arg)
			if !ok {
				continue
			}
			lower := strings.ToLower(text)
			for _, jargon := range frameworkJargon {
				if strings.Contains(lower, jargon) {
					t.Errorf("%s: diagnostic text contains framework jargon %q:\n%s",
						call.file, jargon, text)
				}
			}
		}
	}
}

// The same scan over the shared diagnostic helpers, which produce most of the
// text a user sees and are not themselves AddError call sites.
func TestDiagnosticHelperTextAvoidsFrameworkJargon(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(".", "diagnostics.go"))
	if err != nil {
		t.Fatalf("reading diagnostics.go: %v", err)
	}

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "diagnostics.go", source, 0)
	if err != nil {
		t.Fatalf("parsing diagnostics.go: %v", err)
	}

	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		lower := strings.ToLower(text)
		for _, jargon := range frameworkJargon {
			if strings.Contains(lower, jargon) {
				t.Errorf("diagnostics.go: helper text contains framework jargon %q:\n%s",
					jargon, text)
			}
		}
		return true
	})
}

// Nothing credential-shaped may be formatted into a diagnostic. This catches the
// pattern where a whole config or client struct is interpolated with %v, which
// is the usual way a token ends up on someone's terminal.
func TestNoDiagnosticFormatsWholeConfigStructs(t *testing.T) {
	banned := []string{
		"%v\", cfg",
		"%v\", config",
		"%+v\", cfg",
		"%+v\", config",
		"%v\", c.",
		"%+v\", r.client",
		"%v\", req",
		"%+v\", req",
	}

	for name := range providerSourceFiles(t) {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		text := string(source)
		for _, pattern := range banned {
			if strings.Contains(text, pattern) {
				t.Errorf("%s: formats a whole struct into a message (%q), which risks "+
					"printing credentials", name, pattern)
			}
		}
	}
}

// Diagnostics must never name the provider's own credential fields in a way
// that could render their values.
func TestNoDiagnosticInterpolatesCredentialValues(t *testing.T) {
	banned := []string{
		"cfg.Password.ValueString()",
		"password.ValueString()",
		"c.password",
		"c.token",
		"basicAuthHeader",
	}

	for name := range providerSourceFiles(t) {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		for _, pattern := range banned {
			if strings.Contains(string(source), pattern) {
				t.Errorf("%s: references %q, which must never reach a diagnostic",
					name, pattern)
			}
		}
	}
}
