package provider

// Diagnostic construction for the whole provider. The rules these helpers
// encode are written up in docs/development/diagnostic-guidelines.md; the short
// version is that a diagnostic names the infrastructure object it failed on,
// explains the failure in operational terms, and only then shows what
// HyperCloud actually said.
//
// Everything here is deterministic and free of Terraform framework types on the
// way in, so the rendered text can be asserted directly in tests.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// objectRef identifies the piece of infrastructure an operation acted on. It is
// what turns "Unable to read resource" into "Unable to read network
// \"frontend\"", so every diagnostic that concerns a specific object carries
// one.
type objectRef struct {
	// Kind is the infrastructure noun as a user would say it: "network", "VM",
	// "image", "security group", "group", "cluster". Lower case; it is
	// capitalised at the start of a sentence where needed.
	Kind string
	// Name is the object's name, when known. Empty for lookups by ID.
	Name string
	// ID is the object's HyperCloud ID, when known. Empty before creation.
	ID string
}

// refByName describes an object identified only by name.
func refByName(kind, name string) objectRef { return objectRef{Kind: kind, Name: name} }

// refByID describes an object identified only by its HyperCloud ID.
func refByID(kind, id string) objectRef { return objectRef{Kind: kind, ID: id} }

// ref describes an object whose name and ID are both known.
func ref(kind, name, id string) objectRef { return objectRef{Kind: kind, Name: name, ID: id} }

// String renders the reference the way it reads mid-sentence, preferring the
// name (which the user wrote) and adding the ID (which they can look up) when
// both are known.
func (o objectRef) String() string {
	switch {
	case o.Name != "" && o.ID != "":
		return fmt.Sprintf("%s %q (ID %s)", o.Kind, o.Name, o.ID)
	case o.Name != "":
		return fmt.Sprintf("%s %q", o.Kind, o.Name)
	case o.ID != "":
		return fmt.Sprintf("%s %s", o.Kind, o.ID)
	default:
		return o.Kind
	}
}

// short renders the reference without the parenthesised ID, for summary lines
// where the ID would crowd out the part the user recognises.
func (o objectRef) short() string {
	if o.Name != "" {
		return fmt.Sprintf("%s %q", o.Kind, o.Name)
	}
	return o.String()
}

// capitalised renders the reference at the start of a sentence.
func (o objectRef) capitalised() string {
	s := o.String()
	if s == "" {
		return s
	}
	// Only the leading kind word is ours to capitalise; a quoted name must be
	// left exactly as the user wrote it.
	return strings.ToUpper(s[:1]) + s[1:]
}

// apiError turns a failed Manifold API call into a Terraform diagnostic.
//
// The three parts compose into one phrase that reads after "while":
//
//	action      gerund verb, e.g. "reading", "renaming", "creating"
//	obj         what it acted on, e.g. network "frontend" (ID 42)
//	qualifiers  optional trailing clauses, e.g. `to "frontend-v2"`
//
// giving `while renaming network "frontend" (ID 42) to "frontend-v2"`. Keeping
// the object in the middle is what makes the qualifier form read correctly;
// folding it into the action produces "renaming to X network Y".
func apiError(diags *diag.Diagnostics, action string, obj objectRef, err error, qualifiers ...string) {
	summary, detail := apiErrorText(action, obj, err, qualifiers...)
	diags.AddError(summary, detail)
}

// apiErrorText is apiError's rendering, split out so tests can assert on the
// exact strings without constructing a diag.Diagnostics.
func apiErrorText(action string, obj objectRef, err error, qualifiers ...string) (summary, detail string) {
	what := strings.TrimSpace(strings.Join(append([]string{action, obj.String()}, qualifiers...), " "))

	switch {
	case client.IsReauthFailure(err):
		return "HyperCloud authentication expired and reauthentication failed",
			join(
				fmt.Sprintf("The session used for %s expired, and logging in again with the "+
					"configured credentials was rejected.", what),
				"The credentials worked earlier in this run, so they have most likely been changed, "+
					"revoked, or the account has been disabled since Terraform started.",
				serverSays(err),
			)

	case client.IsUnauthorized(err):
		return "Authentication to HyperCloud failed",
			join(
				fmt.Sprintf("HyperCloud rejected the configured credentials while %s.", what),
				"Check the username and password supplied to the provider (or the "+
					envUsername+" and "+envPassword+" environment variables). "+
					"A password that works in the dashboard but not here is usually a trailing "+
					"newline in a CI variable.",
				serverSays(err),
			)

	case client.IsForbidden(err):
		return fmt.Sprintf("Permission denied while %s", what),
			join(
				fmt.Sprintf("HyperCloud accepted the credentials, but this account does not have "+
					"permission for this operation on %s.", obj),
				"This is an authorisation problem, not a login problem: the account exists and the "+
					"password is correct, but it lacks the required permission on this object — or the "+
					"object belongs to a group the account cannot administer.",
				serverSays(err),
			)

	case client.IsNotFound(err):
		return fmt.Sprintf("No %s exists", obj.String()),
			join(
				fmt.Sprintf("The provider was %s when HyperCloud reported that it does not exist.", what),
				"It may have been deleted outside Terraform, or the ID may belong to an object this "+
					"account cannot see.",
				serverSays(err),
			)

	case client.IsConflict(err):
		return fmt.Sprintf("Unable to finish %s", what),
			join(
				fmt.Sprintf("HyperCloud rejected the request as conflicting with the current state of %s.", obj),
				"This normally means another object still depends on it, or it is locked by an "+
					"operation that has not finished. The server's explanation below usually names "+
					"the blocking object.",
				serverSays(err),
			)

	case client.IsRateLimited(err):
		return "HyperCloud is rate limiting requests",
			join(
				fmt.Sprintf("HyperCloud returned 429 Too Many Requests while %s.", what),
				"Terraform sends requests in parallel by default. Re-run the apply, and if it keeps "+
					"happening lower the parallelism (terraform apply -parallelism=1).",
				serverSays(err),
			)

	case client.IsServerError(err):
		apiErr, _ := client.APIErrorFrom(err)
		return fmt.Sprintf("HyperCloud failed while %s", what),
			join(
				fmt.Sprintf("HyperCloud returned %s while %s. This is a server-side failure, not a "+
					"problem with the Terraform configuration.", statusText(apiErr.StatusCode), what),
				"Retry the apply. If it persists, the cluster logs for this request will have more "+
					"than the API returned.",
				serverSays(err),
			)

	case client.IsTLSError(err):
		return "Unable to verify the HyperCloud TLS certificate",
			join(
				fmt.Sprintf("The certificate presented by the HyperCloud API could not be verified by "+
					"this system while %s.", what),
				"Install the cluster's CA certificate into the trust store of the machine running "+
					"Terraform. For an isolated lab environment only, insecure_skip_verify = true "+
					"bypasses the check — do not use it against a production cluster.",
				underlying("TLS error", err),
			)

	case client.IsUnreachable(err):
		return "Cannot reach the HyperCloud API",
			join(
				fmt.Sprintf("The HyperCloud API could not be contacted while %s.", what),
				"Check that the endpoint host and port are correct and reachable from this machine, "+
					"and that no firewall or proxy is blocking the connection.",
				underlying("Connection error", err),
			)

	case client.IsMethodNotAllowed(err):
		// Not a rejection of the request's contents: the address matched a route
		// on the server and the method did not. Nothing in the configuration
		// caused this and nothing the user changes will fix it, so the message
		// must not send them to their .tf file.
		apiErr, _ := client.APIErrorFrom(err)
		return fmt.Sprintf("HyperCloud does not support %s", what),
			join(
				fmt.Sprintf("The provider sent %s %s, and HyperCloud answered %s. The address exists "+
					"on this cluster, but it does not accept that method.",
					apiErr.Method, apiErr.Path, statusText(apiErr.StatusCode)),
				"This is not something your Terraform configuration caused, and changing it will not "+
					"help. The provider and this HyperCloud release disagree about which operations "+
					"the endpoint offers — usually because the provider is built against a different "+
					"API version than the cluster is running.",
				allowedMethods(apiErr),
				"Please report this, including the provider version and the cluster's version from "+
					"the hypercloud_system_version data source. In the meantime the operation has to "+
					"be performed outside Terraform; if it was a delete, remove the resource from "+
					"state afterwards so Terraform stops tracking it.",
				serverSays(err),
			)

	case client.IsBadRequest(err):
		apiErr, _ := client.APIErrorFrom(err)
		return fmt.Sprintf("HyperCloud rejected %s", what),
			join(
				fmt.Sprintf("HyperCloud returned %s while %s, meaning it understood the request and "+
					"refused it.", statusText(apiErr.StatusCode), what),
				"The server's explanation below says what it objected to; it is usually a value in "+
					"the resource configuration that HyperCloud does not accept.",
				serverSays(err),
			)
	}

	// Everything else: the provider genuinely does not know what went wrong, so
	// it says so rather than inventing an explanation.
	return fmt.Sprintf("Unable to finish %s", what),
		join(
			fmt.Sprintf("The provider could not complete %s, and the failure did not match any "+
				"condition it knows how to explain.", what),
			underlying("Underlying error", err),
		)
}

// serverSays renders the server's own words as a labelled block, or nothing at
// all when the server supplied none. Quoting an empty body would suggest the
// provider is withholding something.
func serverSays(err error) string {
	apiErr, ok := client.APIErrorFrom(err)
	if !ok {
		return ""
	}
	msg := strings.TrimSpace(apiErr.ServerMessage())
	if msg == "" {
		return ""
	}
	out := "HyperCloud response:\n" + indent(msg)
	// Manifold's own error code is independent of the HTTP status and is the
	// identifier a SoftIron support engineer will ask for.
	if apiErr.Code != 0 {
		out += fmt.Sprintf("\n\nHyperCloud error code: %d", apiErr.Code)
	}
	return out
}

// allowedMethods reports what the endpoint does accept, from the server's Allow
// header. This is the single most useful fact in a 405 — it distinguishes "this
// operation was never implemented here" from "it moved to a different verb" —
// so when the server omits it, the diagnostic says so rather than staying quiet
// and leaving the reader to wonder whether the provider checked.
func allowedMethods(apiErr *client.APIError) string {
	if apiErr == nil {
		return ""
	}
	if len(apiErr.Allow) == 0 {
		return "HyperCloud did not say which methods the endpoint does accept (it returned no Allow " +
			"header), so the provider cannot suggest an alternative."
	}
	return fmt.Sprintf("HyperCloud reports that this endpoint accepts: %s.",
		strings.Join(apiErr.Allow, ", "))
}

// underlying renders a non-API error as supplemental technical detail, kept
// after the explanation rather than instead of it.
func underlying(label string, err error) string {
	if err == nil {
		return ""
	}
	return label + ":\n" + indent(err.Error())
}

// statusText renders an HTTP status as a user would see it quoted in support
// tickets, e.g. "500 Internal Server Error".
func statusText(code int) string {
	if name := httpStatusName(code); name != "" {
		return fmt.Sprintf("%d %s", code, name)
	}
	return fmt.Sprintf("status %d", code)
}

// httpStatusName covers the statuses the Manifold API actually returns. Going
// through net/http.StatusText would also work, but this keeps the set the
// provider claims to understand explicit.
func httpStatusName(code int) string {
	switch code {
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 409:
		return "Conflict"
	case 422:
		return "Unprocessable Entity"
	case 429:
		return "Too Many Requests"
	case 500:
		return "Internal Server Error"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	default:
		return ""
	}
}

// join assembles a detail body from paragraphs, dropping the empty ones so a
// missing server message does not leave a blank gap.
func join(paragraphs ...string) string {
	kept := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n\n")
}

// indent offsets a quoted block so the server's words are visibly not the
// provider's in Terraform's CLI output.
func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return strings.Join(lines, "\n")
}

// --- Asynchronous operations -------------------------------------------------

// waitFailure explains a failed wait for an asynchronous HyperCloud operation.
//
// The distinction that matters to the reader is whether the deadline expired
// (the object probably still exists and is still working) or the object reached
// a state it can never leave (it will never succeed). Both arrive here as an
// error from the client's polling loops, so this decides which story to tell
// from whether the context deadline was hit.
type waitFailure struct {
	// Obj is the object being waited on.
	Obj objectRef
	// Goal is what it was waiting to happen, phrased as a noun clause:
	// "become ready", "reach POWEROFF", "be deleted".
	Goal string
	// LastState is the object's last observed state, when the provider saw one.
	LastState string
	// Timeout is the configured timeout that expired.
	Timeout time.Duration
	// TimeoutAttr is the timeouts block key the user would raise, e.g. "create".
	TimeoutAttr string
	// StillExists tells the reader whether the object is expected to be present
	// in HyperCloud after this failure.
	StillExists bool
	// Err is the underlying error from the polling loop.
	Err error
}

// addTo appends the rendered diagnostic.
func (w waitFailure) addTo(diags *diag.Diagnostics) {
	summary, detail := w.text()
	diags.AddError(summary, detail)
}

func (w waitFailure) text() (summary, detail string) {
	timedOut := errors.Is(w.Err, context.DeadlineExceeded)

	// A wait that failed for a reason other than the clock is not a timeout,
	// and saying "timed out" would send the reader looking for the wrong fix.
	if !timedOut {
		// Auth, permission and connection failures during a wait are better
		// explained by the API classifier, which knows what they mean.
		if isClassifiedError(w.Err) {
			return apiErrorText(fmt.Sprintf("waiting for %s to %s", w.Obj.Kind, w.Goal), w.Obj, w.Err)
		}
		return fmt.Sprintf("%s did not %s", w.Obj.capitalised(), w.Goal),
			join(
				fmt.Sprintf("HyperCloud accepted the request, but %s stopped making progress toward "+
					"%s.%s", w.Obj, w.Goal, lastStateClause(w.LastState)),
				w.existenceAdvice(),
				underlying("Underlying error", w.Err),
			)
	}

	return fmt.Sprintf("Timed out waiting for %s to %s", w.Obj.short(), w.Goal),
		join(
			fmt.Sprintf("HyperCloud accepted the request, but %s did not %s before the %s timeout "+
				"expired.%s", w.Obj, w.Goal, w.timeoutDescription(), lastStateClause(w.LastState)),
			w.existenceAdvice(),
			w.raiseTimeoutAdvice(),
		)
}

// lastStateClause reports the state the object was stuck in, which is the single
// most useful fact for deciding whether to wait longer or intervene.
func lastStateClause(state string) string {
	if state == "" {
		return ""
	}
	return fmt.Sprintf(" Its last observed state was %s.", state)
}

// timeoutDescription names the timeout in the units the user configured it in.
func (w waitFailure) timeoutDescription() string {
	if w.Timeout <= 0 {
		return "configured"
	}
	return w.Timeout.String()
}

// existenceAdvice tells the reader what to check in HyperCloud, which differs
// entirely between "we were building it" and "we were tearing it down".
func (w waitFailure) existenceAdvice() string {
	if w.StillExists {
		return fmt.Sprintf("The %s may still exist in HyperCloud and may still be working. Check its "+
			"current state before retrying.", w.Obj.Kind)
	}
	return fmt.Sprintf("The %s has not been removed from Terraform state, because the provider could "+
		"not confirm it was gone. Check whether %s still exists in HyperCloud before retrying the "+
		"destroy.", w.Obj.Kind, w.Obj)
}

// raiseTimeoutAdvice points at the specific knob to turn, with the syntax.
func (w waitFailure) raiseTimeoutAdvice() string {
	if w.TimeoutAttr == "" {
		return ""
	}
	return fmt.Sprintf("If the operation legitimately takes this long on this cluster, raise the "+
		"timeout:\n\n  timeouts {\n    %s = \"%s\"\n  }",
		w.TimeoutAttr, longerThan(w.Timeout))
}

// longerThan suggests a timeout comfortably above the one that expired, so the
// example is usable as written rather than repeating the failing value.
func longerThan(d time.Duration) string {
	if d <= 0 {
		return "30m"
	}
	return (2 * d).Round(time.Minute).String()
}

// isClassifiedError reports whether the API-error classifier has something
// specific to say about this error, as opposed to falling through to its
// "unknown cause" branch.
func isClassifiedError(err error) bool {
	return client.IsUnauthorized(err) || client.IsForbidden(err) || client.IsNotFound(err) ||
		client.IsConflict(err) || client.IsRateLimited(err) || client.IsServerError(err) ||
		client.IsMethodNotAllowed(err) || client.IsBadRequest(err) || client.IsTLSError(err) ||
		client.IsUnreachable(err) || client.IsReauthFailure(err)
}

// --- Deletion ----------------------------------------------------------------

// deleteBlocked explains a destroy that HyperCloud refused or could not be
// confirmed. Delete is the operation where a vague message does the most harm,
// because the user has to decide whether the object still exists.
func deleteBlocked(diags *diag.Diagnostics, obj objectRef, err error) {
	summary, detail := deleteBlockedText(obj, err)
	diags.AddError(summary, detail)
}

func deleteBlockedText(obj objectRef, err error) (summary, detail string) {
	// A conflict on delete has one overwhelmingly likely cause, and the provider
	// should say it rather than making the user infer it from a 409.
	if client.IsConflict(err) {
		return fmt.Sprintf("Unable to delete %s", obj.short()),
			join(
				fmt.Sprintf("HyperCloud refused to delete %s because something still depends on it.", obj),
				fmt.Sprintf("A %s cannot be deleted while it is still attached to or in use by another "+
					"object. Remove the dependency first, then retry the destroy. The server's "+
					"explanation below usually names what is holding it.", obj.Kind),
				serverSays(err),
			)
	}
	return apiErrorText("deleting", obj, err)
}

// --- Name resolution ---------------------------------------------------------

// maxListedNames caps a candidate list in a diagnostic. Past this the list stops
// being something a human scans and starts burying the near match that actually
// explains the failure.
const maxListedNames = 15

// Reasons a requested name failed to match an existing one. They are phrased to
// drop into "differs from the requested name only in ___".
const (
	reasonCase       = "capitalisation"
	reasonWhitespace = "surrounding whitespace"
	reasonCaseSpace  = "capitalisation and surrounding whitespace"
	reasonInnerSpace = "internal spacing"
	reasonSpelling   = "spelling"
)

// nameMatch is a candidate for a name the user meant to type.
type nameMatch struct {
	Name   string
	Reason string
}

// nearestName finds the visible name most likely to be the one intended.
//
// The order is deliberate: a difference in case or whitespace is a *fact* the
// provider can state, whereas a spelling suggestion is a guess. The exact
// explanations are therefore tried first, and the guess only runs when none of
// them applies. A wrong suggestion is worse than no suggestion, so the fuzzy
// tier is deliberately conservative.
func nearestName(want string, candidates []string) (nameMatch, bool) {
	// An exact match has nothing to explain. Callers reach here after their own
	// exact lookup failed, but the helper must not claim a name "differs only in
	// capitalisation" from itself if it is ever used somewhere that did match.
	for _, c := range candidates {
		if c == want {
			return nameMatch{}, false
		}
	}

	trimmed := strings.TrimSpace(want)
	padded := trimmed != want

	// Exact but for surrounding whitespace.
	if padded {
		for _, c := range candidates {
			if c == trimmed {
				return nameMatch{Name: c, Reason: reasonWhitespace}, true
			}
		}
	}
	// Exact but for case (and possibly surrounding whitespace too).
	for _, c := range candidates {
		if strings.EqualFold(c, trimmed) {
			if padded {
				return nameMatch{Name: c, Reason: reasonCaseSpace}, true
			}
			return nameMatch{Name: c, Reason: reasonCase}, true
		}
	}
	// Exact but for internal spacing — "web  server" vs "web server". This is
	// invisible on screen, so it is worth naming explicitly.
	wantCollapsed := collapseSpaces(trimmed)
	for _, c := range candidates {
		if strings.EqualFold(collapseSpaces(c), wantCollapsed) && collapseSpaces(c) != "" {
			return nameMatch{Name: c, Reason: reasonInnerSpace}, true
		}
	}

	return nearestByEditDistance(trimmed, candidates)
}

// nearestByEditDistance is the fuzzy tier: a single best guess, or nothing.
func nearestByEditDistance(want string, candidates []string) (nameMatch, bool) {
	wantRunes := []rune(strings.ToLower(want))
	if len(wantRunes) == 0 {
		return nameMatch{}, false
	}

	best, bestDist := "", -1
	for _, c := range candidates {
		d := levenshtein(wantRunes, []rune(strings.ToLower(c)))
		// Ties go to the name that sorts first, so the suggestion is stable
		// regardless of the order the API listed objects in.
		if bestDist == -1 || d < bestDist || (d == bestDist && c < best) {
			best, bestDist = c, d
		}
	}
	if best == "" || bestDist <= 0 {
		return nameMatch{}, false
	}
	// The edit must be small in absolute terms *and* small relative to the name.
	// Without the relative test, short names attract nonsense suggestions: "dev"
	// is three edits from "web", which is not a typo, it is a different network.
	// The length is counted in runes so a non-ASCII name is measured fairly.
	if bestDist > 3 || bestDist*3 > len(wantRunes) {
		return nameMatch{}, false
	}
	return nameMatch{Name: best, Reason: reasonSpelling}, true
}

// collapseSpaces reduces every run of whitespace to a single space.
func collapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// levenshtein is the standard edit distance over runes, used only to suggest a
// likely intended name. It takes rune slices so callers converting from a
// non-ASCII name pay the conversion once.
func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(min(curr[j-1]+1, prev[j]+1), prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// notFoundByName builds the detail for a name lookup that matched nothing.
//
// The three ways this goes wrong in practice are a misspelling, a name that
// differs only in case or whitespace, and an account that cannot see the
// object — so the message leads with whichever of those the evidence supports
// rather than making the reader diff two strings by eye.
func notFoundByName(kind, plural, want string, candidates []string) string {
	var b strings.Builder

	match, found := nearestName(want, candidates)
	if found {
		if match.Reason == reasonSpelling {
			fmt.Fprintf(&b, "Did you mean %q?\n\n", match.Name)
		} else {
			// The listed name looks identical at a glance, so say outright that
			// the difference is real and that matching is exact.
			fmt.Fprintf(&b, "A %s named %q exists; it differs from the requested name only in %s. "+
				"%s names are matched exactly.\n\n", kind, match.Name, match.Reason, capitaliseFirst(kind))
		}
	}

	fmt.Fprintf(&b, "%s visible to this account: %s.\n\n",
		capitaliseFirst(plural), listNames(candidates, match.Name))
	fmt.Fprintf(&b, "If the %s exists but is not listed, the authenticating account cannot see it — "+
		"check its permissions, or pass the numeric %s ID directly via \"id\".", kind, kind)

	return b.String()
}

// duplicateNameDetail explains a name lookup that matched more than one object,
// listing the IDs that disambiguate them. Name-based lookup cannot pick one, so
// the fix is always to switch to an ID.
func duplicateNameDetail(kind, plural, want string, ids []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d %s named %q are visible to this account. Name-based lookup must identify "+
		"exactly one %s, so it cannot choose between them.\n\n", len(ids), plural, want, kind)
	b.WriteString("Set \"id\" to one of these instead of \"name\":\n\n")

	shown, omitted := capped(ids, maxListedNames)
	for _, id := range shown {
		fmt.Fprintf(&b, "  %s (ID: %s)\n", want, id)
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "  ... and %d more\n", omitted)
	}
	return strings.TrimRight(b.String(), "\n")
}

// listNames renders candidate names for a diagnostic: sorted, capped, and with
// the suggested name pulled to the front so it survives truncation. On a large
// cluster this is the difference between a readable message and a wall of text.
func listNames(names []string, first string) string {
	if len(names) == 0 {
		return "(none)"
	}

	rest := make([]string, 0, len(names))
	for _, n := range names {
		if n != first {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	if first != "" {
		rest = append([]string{first}, rest...)
	}

	shown, omitted := capped(rest, maxListedNames)
	quoted := make([]string, len(shown))
	for i, n := range shown {
		quoted[i] = fmt.Sprintf("%q", n)
	}
	out := strings.Join(quoted, ", ")
	if omitted > 0 {
		out += fmt.Sprintf(", and %d more", omitted)
	}
	return out
}

// capped truncates a slice to n entries, reporting how many were dropped.
func capped[T any](in []T, n int) (shown []T, omitted int) {
	if len(in) <= n {
		return in, 0
	}
	return in[:n], len(in) - n
}

// capitaliseFirst upper-cases the first character of a sentence fragment.
func capitaliseFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// --- Import ------------------------------------------------------------------

// invalidImportID explains an import ID the provider cannot parse, and shows the
// command that would have worked. A user importing something has a terminal
// open and a command in their history; the fix belongs in the message.
func invalidImportID(diags *diag.Diagnostics, kind, resourceType, got string) {
	diags.AddError(
		fmt.Sprintf("Invalid %s import ID %q", kind, got),
		join(
			fmt.Sprintf("HyperCloud %s imports use the numeric %s ID, and %q is not a number.",
				kind, kind, got),
			fmt.Sprintf("Find the ID in the HyperCloud dashboard or with the matching data source, "+
				"then import it directly:\n\n  terraform import %s.example 482", resourceType),
		),
	)
}

// --- Provider wiring ---------------------------------------------------------

// providerNotConfigured reports a resource reached without a usable client.
// This only happens when provider configuration already failed, so the useful
// thing to say is "look at the earlier error", not "the client was nil".
func providerNotConfigured(diags *diag.Diagnostics) {
	diags.AddError(
		"HyperCloud provider is not configured",
		join(
			"This resource needs a configured connection to HyperCloud, and the provider did not "+
				"establish one.",
			"An earlier error in this run explains why — most often a missing endpoint, username, "+
				"or password in the provider block or the HYPERCLOUD_* environment variables. Fix "+
				"that error and re-run.",
		),
	)
}

// corruptStateID reports an ID in Terraform state that is not a HyperCloud ID.
// The user did not type this value, so the message has to point at how it got
// there rather than asking them to correct it.
func corruptStateID(diags *diag.Diagnostics, kind, resourceType, got string) {
	diags.AddError(
		fmt.Sprintf("Terraform state holds an unusable %s ID", kind),
		join(
			fmt.Sprintf("The %s ID recorded in Terraform state is %q, which is not a numeric "+
				"HyperCloud ID. The provider cannot look the %s up.", kind, got, kind),
			fmt.Sprintf("State was most likely hand-edited or written by a different provider "+
				"version. Remove the resource from state and import it again with the correct "+
				"ID:\n\n  terraform state rm %s.example\n  terraform import %s.example 482",
				resourceType, resourceType),
		),
	)
}
