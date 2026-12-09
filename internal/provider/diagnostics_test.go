package provider

// These tests assert the text a user actually reads. Checking only that a
// diagnostic was raised would pass just as happily for "API request failed",
// which is the failure mode this whole layer exists to prevent — so the
// assertions are on summary wording, the presence of the specific fact that
// explains the failure, and the absence of anything the user should never see.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// apiErr builds an *client.APIError as the client would produce it from a
// server response, so tests exercise the real parsing path.
func apiErr(t *testing.T, status int, body string) error {
	t.Helper()
	return client.NewAPIError(http.MethodGet, "v3-preview/cloud/network/42", status, []byte(body))
}

// mustContain fails the test with the whole rendered text, because a diagnostic
// assertion that fails without showing the message is not actionable.
func mustContain(t *testing.T, label, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s should contain %q, got:\n%s", label, w, got)
		}
	}
}

func mustNotContain(t *testing.T, label, got string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(got, u) {
			t.Errorf("%s should not contain %q, got:\n%s", label, u, got)
		}
	}
}

// --- HTTP status translation -------------------------------------------------

// Each status means something different operationally. Collapsing them into one
// message is the single most common way a provider wastes a user's afternoon.
func TestAPIErrorDistinguishesStatuses(t *testing.T) {
	obj := ref("network", "frontend", "42")

	cases := []struct {
		name        string
		status      int
		body        string
		wantSummary string
		detail      []string
		absent      []string
	}{
		{
			name:        "400 blames the request contents, not the user's login",
			status:      400,
			body:        `{"code":22,"error":"invalid VN_MAD","details":["VN_MAD must be one of: bridge, fw, 802.1Q"]}`,
			wantSummary: `HyperCloud rejected reading network "frontend" (ID 42)`,
			detail: []string{
				"400 Bad Request",
				"understood the request and refused it",
				"VN_MAD must be one of: bridge, fw, 802.1Q",
				"HyperCloud error code: 22",
			},
		},
		{
			name:        "401 is a login problem",
			status:      401,
			body:        `{"error":"invalid credentials"}`,
			wantSummary: "Authentication to HyperCloud failed",
			detail:      []string{"rejected the configured credentials", "HYPERCLOUD_USERNAME", "trailing newline"},
			absent:      []string{"permission"},
		},
		{
			name:        "403 says the credentials were fine",
			status:      403,
			body:        `{"error":"not authorized"}`,
			wantSummary: `Permission denied while reading network "frontend" (ID 42)`,
			detail: []string{
				`this account does not have permission for this operation on network "frontend" (ID 42)`,
				"authorisation problem, not a login problem",
			},
		},
		{
			name:        "404 names the object that does not exist",
			status:      404,
			body:        `{"error":"not found"}`,
			wantSummary: `No network "frontend" (ID 42) exists`,
			detail: []string{
				`The provider was reading network "frontend" (ID 42) when HyperCloud reported that it does not exist.`,
				"deleted outside Terraform", "cannot see",
			},
		},
		{
			name:        "409 points at the dependency",
			status:      409,
			body:        `{"error":"network in use","details":["2 VMs are attached"]}`,
			wantSummary: `Unable to finish reading network "frontend" (ID 42)`,
			detail:      []string{"conflicting with the current state", "2 VMs are attached"},
		},
		{
			name:        "429 explains the retry, including parallelism",
			status:      429,
			body:        `{"error":"slow down"}`,
			wantSummary: "HyperCloud is rate limiting requests",
			detail:      []string{"429 Too Many Requests", "-parallelism=1"},
		},
		{
			name:        "500 does not blame the user",
			status:      500,
			body:        `{"error":"internal error"}`,
			wantSummary: `HyperCloud failed while reading network "frontend" (ID 42)`,
			detail:      []string{"500 Internal Server Error", "server-side failure, not a problem with the Terraform configuration"},
		},
		{
			name:        "503 is treated as a server failure too",
			status:      503,
			body:        `{"error":"unavailable"}`,
			wantSummary: `HyperCloud failed while reading network "frontend" (ID 42)`,
			detail:      []string{"503 Service Unavailable"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary, detail := apiErrorText("reading", obj, apiErr(t, tc.status, tc.body))
			if summary != tc.wantSummary {
				t.Errorf("summary = %q, want %q", summary, tc.wantSummary)
			}
			mustContain(t, "detail", detail, tc.detail...)
			mustNotContain(t, "detail", detail, tc.absent...)
		})
	}
}

// A 405 means the provider and the cluster disagree about the API, which the
// user did not cause and cannot fix by editing their configuration. Reporting it
// as a rejected request — which it was, before this case existed — sends them to
// their .tf file for a problem that is not there.
func TestMethodNotAllowedBlamesTheAPIMismatchNotTheConfig(t *testing.T) {
	err := client.NewAPIError(http.MethodDelete,
		"v3-preview/cloud/security-group/251", 405, []byte(`{"error":"Method Not Allowed"}`))

	summary, detail := apiErrorText("deleting", ref("security group", "web", "251"), err)

	if summary != `HyperCloud does not support deleting security group "web" (ID 251)` {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail,
		"DELETE v3-preview/cloud/security-group/251",
		"405 Method Not Allowed",
		"The address exists on this cluster, but it does not accept that method",
		"not something your Terraform configuration caused",
		"built against a different API version",
		"hypercloud_system_version",
		"remove the resource from state afterwards")

	// The wording used for a genuine content rejection would be actively
	// misleading here.
	mustNotContain(t, "detail", detail,
		"a value in the resource configuration that HyperCloud does not accept",
		"understood the request and refused it")
}

// The Allow header is the only thing that says what the endpoint *does* offer,
// so it has to reach the message.
func TestMethodNotAllowedSurfacesTheAllowedMethods(t *testing.T) {
	srv := newMethodNotAllowedServer(t, "GET, PATCH")
	err := newTestClient(t, srv).DeleteSecurityGroup(context.Background(), 251)
	if err == nil {
		t.Fatal("expected a 405")
	}

	_, detail := apiErrorText("deleting", ref("security group", "web", "251"), err)
	mustContain(t, "detail", detail, "this endpoint accepts: GET, PATCH")
}

// When the server omits Allow, the message says so rather than going quiet and
// leaving the reader unsure whether the provider even looked.
func TestMethodNotAllowedWithoutAllowHeaderSaysSo(t *testing.T) {
	err := client.NewAPIError(http.MethodDelete, "v3-preview/cloud/security-group/251", 405, nil)
	_, detail := apiErrorText("deleting", ref("security group", "web", "251"), err)

	mustContain(t, "detail", detail, "did not say which methods the endpoint does accept")
	mustNotContain(t, "detail", detail, "this endpoint accepts:")
}

// A malformed error body is not a reason to lose the status. The user still
// needs to know a 500 happened even when the server said nothing parseable.
func TestAPIErrorSurvivesMalformedErrorBody(t *testing.T) {
	summary, detail := apiErrorText("reading", ref("network", "frontend", "42"),
		apiErr(t, 500, "<html><body>502 Bad Gateway</body></html>"))

	mustContain(t, "summary", summary, "HyperCloud failed")
	mustContain(t, "detail", detail, "500 Internal Server Error", "502 Bad Gateway")
}

// An empty body must not produce a dangling "HyperCloud response:" header
// suggesting the provider is hiding something.
func TestAPIErrorWithEmptyBodyOmitsTheQuoteBlock(t *testing.T) {
	_, detail := apiErrorText("reading", ref("network", "frontend", "42"), apiErr(t, 500, ""))
	mustNotContain(t, "detail", detail, "HyperCloud response:")
	mustContain(t, "detail", detail, "500 Internal Server Error")
}

// Manifold's error code is only meaningful when the server sent one; a zero
// would send a support engineer looking for error 0.
func TestAPIErrorOmitsAbsentErrorCode(t *testing.T) {
	_, detail := apiErrorText("reading", ref("network", "frontend", "42"),
		apiErr(t, 400, `{"error":"nope"}`))
	mustNotContain(t, "detail", detail, "HyperCloud error code")
}

// --- Authentication vs authorisation -----------------------------------------

// A session that worked and then stopped working is a different problem from
// credentials that were never right, and the remedy differs.
func TestReauthFailureIsDistinctFromBadCredentials(t *testing.T) {
	srv := newFailingLoginServer(t)
	c := newTestClient(t, srv.URL)

	// Prime a valid token, then make the server reject everything so the
	// request 401s, re-login is attempted, and that re-login also fails.
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("initial login: %v", err)
	}
	srv.rejectAll()

	_, err := c.GetNetwork(context.Background(), 42)
	if err == nil {
		t.Fatal("expected an error")
	}

	summary, detail := apiErrorText("reading", ref("network", "frontend", "42"), err)
	if summary != "HyperCloud authentication expired and reauthentication failed" {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail, "worked earlier in this run", "changed, revoked, or the account has been disabled")
}

// --- Transport-level failures ------------------------------------------------

func TestUnreachableEndpointDiagnostic(t *testing.T) {
	// A port nothing is listening on: a connection refused, not a TLS or HTTP
	// error, which is the class of failure this branch exists for.
	c := newTestClient(t, "http://127.0.0.1:1")
	_, err := c.GetNetwork(context.Background(), 42)
	if err == nil {
		t.Fatal("expected a connection error")
	}

	summary, detail := apiErrorText("reading", ref("network", "frontend", "42"), err)
	if summary != "Cannot reach the HyperCloud API" {
		t.Errorf("summary = %q, want the unreachable-endpoint summary", summary)
	}
	mustContain(t, "detail", detail, "endpoint host and port are correct", "firewall or proxy")
}

// TLS is the one connection failure with a specific and commonly-needed remedy,
// so it must not be folded into the generic unreachable message.
func TestTLSFailureDiagnosticExplainsTheRemedy(t *testing.T) {
	srv := newSelfSignedTLSServer(t)
	c := newTestClient(t, srv.URL)

	_, err := c.GetNetwork(context.Background(), 42)
	if err == nil {
		t.Fatal("expected a TLS verification error")
	}
	if !client.IsTLSError(err) {
		t.Fatalf("error should classify as TLS, got %v", err)
	}

	summary, detail := apiErrorText("reading", ref("network", "frontend", "42"), err)
	if summary != "Unable to verify the HyperCloud TLS certificate" {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail,
		"Install the cluster's CA certificate",
		"insecure_skip_verify = true",
		"do not use it against a production cluster",
		"x509")

	// Disabling verification must be offered as the lab-only fallback, never as
	// the headline fix.
	if strings.Index(detail, "Install the cluster's CA certificate") >
		strings.Index(detail, "insecure_skip_verify") {
		t.Error("installing the CA must be presented before disabling verification")
	}
}

// --- Timeouts and asynchronous operations ------------------------------------

// "context deadline exceeded" tells the user nothing. A timeout diagnostic has
// to name the resource, the goal, the state it was stuck in, and the knob.
func TestTimeoutDiagnosticNamesStateAndTimeout(t *testing.T) {
	summary, detail := waitFailure{
		Obj:         ref("VM", "web-01", "482"),
		Goal:        "become ready",
		LastState:   "PENDING",
		Timeout:     20 * time.Minute,
		TimeoutAttr: "create",
		StillExists: true,
		Err:         fmt.Errorf("polling instance 482: %w", context.DeadlineExceeded),
	}.text()

	if summary != `Timed out waiting for VM "web-01" to become ready` {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail,
		"HyperCloud accepted the request",
		`VM "web-01" (ID 482) did not become ready before the 20m0s timeout expired`,
		"last observed state was PENDING",
		"may still exist in HyperCloud",
		"timeouts {",
		`create = "40m0s"`)
}

// A wait that failed because the VM entered a dead-end state is not a timeout,
// and saying "timed out" would send the reader to raise a timeout that was
// never the problem.
func TestNonTimeoutWaitFailureIsNotReportedAsATimeout(t *testing.T) {
	summary, detail := waitFailure{
		Obj:         ref("VM", "web-01", "482"),
		Goal:        "become ready",
		LastState:   "FAILED",
		Timeout:     20 * time.Minute,
		TimeoutAttr: "create",
		StillExists: true,
		Err:         errors.New("instance 482 entered terminal state FAILED while waiting to become ready"),
	}.text()

	mustNotContain(t, "summary", summary, "Timed out")
	mustContain(t, "summary", summary, `VM "web-01" (ID 482) did not become ready`)
	mustContain(t, "detail", detail, "last observed state was FAILED", "stopped making progress")
	mustNotContain(t, "detail", detail, "raise the timeout")
}

// A wait interrupted by an auth or permission failure should be explained as
// that failure, not as a stalled resource.
func TestWaitFailureDefersToTheAPIClassifier(t *testing.T) {
	summary, _ := waitFailure{
		Obj:  ref("VM", "web-01", "482"),
		Goal: "become ready",
		Err:  apiErr(t, 403, `{"error":"not authorized"}`),
	}.text()

	mustContain(t, "summary", summary, "Permission denied")
}

// On destroy the user's first question is whether the object still exists. The
// two directions must give opposite, explicit answers.
func TestDeleteTimeoutSaysTheObjectMayStillExist(t *testing.T) {
	_, detail := waitFailure{
		Obj:         ref("network", "frontend", "42"),
		Goal:        "be deleted",
		Timeout:     5 * time.Minute,
		TimeoutAttr: "delete",
		StillExists: false,
		Err:         context.DeadlineExceeded,
	}.text()

	mustContain(t, "detail", detail,
		"has not been removed from Terraform state",
		"could not confirm it was gone",
		`Check whether network "frontend" (ID 42) still exists`)
}

// --- Deletion blocked by a dependency ----------------------------------------

func TestDeleteBlockedNamesTheDependency(t *testing.T) {
	summary, detail := deleteBlockedText(ref("network", "app-network", "42"),
		apiErr(t, 409, `{"error":"cannot delete","details":["network is attached to VM web-01"]}`))

	if summary != `Unable to delete network "app-network"` {
		t.Errorf("summary = %q", summary)
	}
	mustContain(t, "detail", detail,
		"because something still depends on it",
		"Remove the dependency first",
		"network is attached to VM web-01")
}

// A delete that failed for a non-dependency reason must not claim a dependency.
func TestDeleteBlockedDoesNotInventADependency(t *testing.T) {
	_, detail := deleteBlockedText(ref("network", "app-network", "42"),
		apiErr(t, 500, `{"error":"boom"}`))
	mustNotContain(t, "detail", detail, "still depends on it")
	mustContain(t, "detail", detail, "server-side failure")
}

// --- Name resolution ---------------------------------------------------------

func TestNearestNamePrefersExactExplanationsOverGuesses(t *testing.T) {
	candidates := []string{"oneadmin", "users", "SoftIron Systems", "backend-prod"}

	cases := []struct {
		name       string
		want       string
		wantName   string
		wantReason string
		wantFound  bool
	}{
		{name: "exact case difference", want: "softiron systems", wantName: "SoftIron Systems", wantReason: reasonCase, wantFound: true},
		{name: "trailing space", want: "SoftIron Systems ", wantName: "SoftIron Systems", wantReason: reasonWhitespace, wantFound: true},
		{name: "leading space", want: " SoftIron Systems", wantName: "SoftIron Systems", wantReason: reasonWhitespace, wantFound: true},
		{name: "case and space together", want: " softiron systems ", wantName: "SoftIron Systems", wantReason: reasonCaseSpace, wantFound: true},
		{name: "internal spacing", want: "SoftIron  Systems", wantName: "SoftIron Systems", wantReason: reasonInnerSpace, wantFound: true},
		{name: "typo", want: "backend-prd", wantName: "backend-prod", wantReason: reasonSpelling, wantFound: true},
		{name: "unrelated", want: "totally-unrelated-thing", wantFound: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, found := nearestName(tc.want, candidates)
			if found != tc.wantFound {
				t.Fatalf("found = %v, want %v (got %+v)", found, tc.wantFound, got)
			}
			if !found {
				return
			}
			if got.Name != tc.wantName || got.Reason != tc.wantReason {
				t.Errorf("got %q/%s, want %q/%s", got.Name, got.Reason, tc.wantName, tc.wantReason)
			}
		})
	}
}

// A wrong suggestion is worse than no suggestion: it sends the operator to
// check infrastructure that was never involved.
func TestNearestNameIsConservative(t *testing.T) {
	cases := []struct {
		name       string
		want       string
		candidates []string
	}{
		{"short names are all far apart", "abc", []string{"xyz"}},
		{"different short network names", "dev", []string{"web", "prd"}},
		{"empty lookup", "", []string{"anything"}},
		{"no candidates", "backend-prd", nil},
		{"exact match is not a suggestion", "backend", []string{"backend"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, found := nearestName(tc.want, tc.candidates); found {
				t.Errorf("should not have suggested %q for %q", got.Name, tc.want)
			}
		})
	}
}

// Long names tolerate proportionally larger edits, because a one-character slip
// in a 30-character name is obviously a typo.
func TestNearestNameAllowsTyposInLongNames(t *testing.T) {
	got, found := nearestName("production-frontend-network", []string{"production-frontend-netwrok"})
	if !found || got.Reason != reasonSpelling {
		t.Fatalf("a transposition in a long name should be suggested, got %+v found=%v", got, found)
	}
}

// Names are compared by rune, so a multi-byte name is measured fairly rather
// than being treated as several edits per character.
func TestNearestNameHandlesUnicode(t *testing.T) {
	got, found := nearestName("café-réseau-principal", []string{"café-reseau-principal", "unrelated"})
	if !found {
		t.Fatal("an accent difference in a long name should be suggested")
	}
	if got.Name != "café-reseau-principal" {
		t.Errorf("suggested %q", got.Name)
	}

	// Case folding must work on non-ASCII too.
	got, found = nearestName("CAFÉ", []string{"café"})
	if !found || got.Reason != reasonCase {
		t.Errorf("non-ASCII case difference should be reported as capitalisation, got %+v found=%v", got, found)
	}
}

// The suggestion must not depend on the order the API happened to return
// objects in, or the same mistake produces different advice on each run.
func TestNearestNameIsDeterministicOnTies(t *testing.T) {
	forward, _ := nearestName("backend-prd", []string{"backend-prod", "backend-pred"})
	reverse, _ := nearestName("backend-prd", []string{"backend-pred", "backend-prod"})
	if forward.Name != reverse.Name {
		t.Errorf("tie broken inconsistently: %q vs %q", forward.Name, reverse.Name)
	}
}

func TestLevenshteinOverRunes(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "abc", 0},
		{"sytems", "systems", 1},
		{"kitten", "sitting", 3},
		{"", "abc", 3},
		{"café", "cafe", 1}, // multi-byte runes count as one edit, not several
		{"日本語", "日本", 1},
	}
	for _, tc := range cases {
		if got := levenshtein([]rune(tc.a), []rune(tc.b)); got != tc.want {
			t.Errorf("levenshtein(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// --- Bounded rendering at cluster scale --------------------------------------

// A diagnostic that prints 400 network names is unreadable in a terminal and
// buries the one line that matters.
func TestListNamesCapsLargeResultSets(t *testing.T) {
	names := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		names = append(names, fmt.Sprintf("network-%03d", i))
	}

	got := listNames(names, "")
	if strings.Count(got, ",") > maxListedNames {
		t.Errorf("list should be capped, got %d entries:\n%s", strings.Count(got, ",")+1, got)
	}
	mustContain(t, "list", got, "and 385 more")
}

func TestListNamesSortsAndPromotesTheSuggestion(t *testing.T) {
	got := listNames([]string{"users", "SoftIron Systems", "oneadmin"}, "")
	if want := `"SoftIron Systems", "oneadmin", "users"`; got != want {
		t.Errorf("listNames = %s, want %s", got, want)
	}

	// The suggested name leads, so capping can never drop the one entry the
	// reader most needs to see.
	got = listNames([]string{"users", "SoftIron Systems", "oneadmin"}, "users")
	if want := `"users", "SoftIron Systems", "oneadmin"`; got != want {
		t.Errorf("listNames with suggestion = %s, want %s", got, want)
	}
}

func TestListNamesWithNoCandidates(t *testing.T) {
	if got := listNames(nil, ""); got != "(none)" {
		t.Errorf("empty candidate list = %q, want (none)", got)
	}
}

// An empty result set means something specific — the account may see nothing at
// all — and must not render as an empty gap.
func TestNotFoundByNameWithNoVisibleObjects(t *testing.T) {
	got := notFoundByName("network", "networks", "frontend", nil)
	mustContain(t, "detail", got, "(none)", "cannot see it", "numeric network ID")
}

func TestDuplicateNameDetailCapsTheIDList(t *testing.T) {
	ids := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		ids = append(ids, fmt.Sprintf("%d", i))
	}
	got := duplicateNameDetail("network", "networks", "backend", ids)
	mustContain(t, "detail", got, "50 networks", `Set "id"`, "backend (ID: 0)", "and 35 more")
}

// --- Import ------------------------------------------------------------------

// A user importing something has a terminal open; the fix belongs in the
// message, not in a documentation page they have to go find.
func TestInvalidImportIDShowsAWorkingCommand(t *testing.T) {
	var diags diag.Diagnostics
	invalidImportID(&diags, "VM", "hypercloud_vm", "vm/web01")

	if got := diags.Errors()[0].Summary(); got != `Invalid VM import ID "vm/web01"` {
		t.Errorf("summary = %q", got)
	}
	detail := diags.Errors()[0].Detail()
	mustContain(t, "detail", detail, "numeric VM ID", "terraform import hypercloud_vm.example 482")
	// Framework vocabulary has no place here; the user typed a CLI argument.
	mustNotContain(t, "detail", detail, "strconv", "ImportStatePassthroughID")
}

// --- State problems ----------------------------------------------------------

// The user did not type this value, so the message must explain how it got
// there rather than asking them to correct their configuration.
func TestCorruptStateIDExplainsRecovery(t *testing.T) {
	var diags diag.Diagnostics
	corruptStateID(&diags, "network", "hypercloud_network", "not-a-number")

	detail := diags.Errors()[0].Detail()
	mustContain(t, "detail", detail,
		"hand-edited or written by a different provider version",
		"terraform state rm hypercloud_network.example",
		"terraform import hypercloud_network.example 482")
	mustNotContain(t, "detail", detail, "strconv", "Atoi")
}

// --- Provider wiring ---------------------------------------------------------

// "The HyperCloud client was not initialised" describes provider internals. The
// user needs to be pointed at the error that actually explains it.
func TestProviderNotConfiguredPointsAtTheRealError(t *testing.T) {
	var diags diag.Diagnostics
	providerNotConfigured(&diags)

	if got := diags.Errors()[0].Summary(); got != "HyperCloud provider is not configured" {
		t.Errorf("summary = %q", got)
	}
	detail := diags.Errors()[0].Detail()
	mustContain(t, "detail", detail, "An earlier error in this run explains why", "HYPERCLOUD_*")
	mustNotContain(t, "detail", detail, "nil", "initialised")
}

// --- Object references -------------------------------------------------------

func TestObjectRefRendering(t *testing.T) {
	cases := []struct {
		ref  objectRef
		want string
	}{
		{ref("network", "frontend", "42"), `network "frontend" (ID 42)`},
		{refByName("network", "frontend"), `network "frontend"`},
		{refByID("network", "42"), "network 42"},
		{objectRef{Kind: "networks"}, "networks"},
	}
	for _, tc := range cases {
		if got := tc.ref.String(); got != tc.want {
			t.Errorf("ref.String() = %q, want %q", got, tc.want)
		}
	}

	// Capitalising a sentence must never touch the user's own name string.
	if got := ref("network", "frontend", "42").capitalised(); got != `Network "frontend" (ID 42)` {
		t.Errorf("capitalised = %q", got)
	}
}

// --- Secrets -----------------------------------------------------------------

// A diagnostic is printed to a terminal and pasted into tickets. Nothing that
// could authenticate to the cluster may appear in one, whatever the server
// echoed back.
func TestDiagnosticsNeverLeakCredentials(t *testing.T) {
	const secret = "fake-credential-value-not-real"

	bodies := []string{
		fmt.Sprintf(`{"error":"login failed for Authorization: Basic %s"}`, secret),
		fmt.Sprintf(`{"error":"bad token","details":["Authorization: Bearer %s"]}`, secret),
		fmt.Sprintf(`{"error":"rejected","details":["password: %s"]}`, secret),
		fmt.Sprintf(`{"error":"rejected","details":["refresh_token=%s"]}`, secret),
		fmt.Sprintf(`{"access_token":"%s","error":"nope"}`, secret),
	}

	for _, body := range bodies {
		for _, status := range []int{400, 401, 403, 500} {
			summary, detail := apiErrorText("reading", ref("network", "frontend", "42"),
				apiErr(t, status, body))
			if strings.Contains(summary+detail, secret) {
				t.Errorf("secret leaked for status %d, body %s:\n%s\n%s", status, body, summary, detail)
			}
		}
	}
}

// The provider must not embed credentials in the URLs it reports either, so an
// endpoint carrying them is rejected outright at configuration time.
func TestEndpointWithEmbeddedCredentialsIsRejected(t *testing.T) {
	_, err := client.New(client.Config{
		Endpoint: "https://admin:hunter2@hypercloud.example.com",
		Username: "u",
		Password: "p",
	})
	if err == nil {
		t.Fatal("an endpoint with embedded credentials must be rejected")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the rejection message must not echo the password: %v", err)
	}
	mustContain(t, "error", err.Error(), "must not embed credentials")
}

// --- Helpers used by the tests above -----------------------------------------

// join must not leave a blank paragraph behind when a section is absent, or
// diagnostics grow ragged gaps as server messages come and go.
func TestJoinDropsEmptyParagraphs(t *testing.T) {
	if got := join("one", "", "  ", "two"); got != "one\n\ntwo" {
		t.Errorf("join = %q", got)
	}
}

func TestIndentMarksQuotedServerText(t *testing.T) {
	if got := indent("line one\nline two"); got != "  line one\n  line two" {
		t.Errorf("indent = %q", got)
	}
}

// A net.Error that is not an API error must classify as unreachable, so a
// dial failure never falls through to the "unknown cause" branch.
func TestUnreachableClassification(t *testing.T) {
	var dnsErr error = &net.DNSError{Err: "no such host", Name: "nope.example"}
	if !client.IsUnreachable(dnsErr) {
		t.Error("a DNS failure should classify as unreachable")
	}
	if client.IsUnreachable(apiErr(t, 500, `{"error":"x"}`)) {
		t.Error("an API error is not an unreachable-endpoint failure")
	}
}
