# Troubleshooting

Symptoms, causes, and fixes for the problems users actually hit.

The provider tries to explain a failure where it happens, so most of what
follows should already be in the error message itself. This page is for
background — the concepts behind the common mistakes — rather than a catalogue
of error strings.

Diagnostics quote HyperCloud's own response under a `HyperCloud response:`
heading, so you can tell the provider's explanation from the server's. Anything
credential-shaped is redacted before it is displayed.

## Authentication failures

**"Authentication to HyperCloud failed"** — the credentials were rejected.
Wrong username/password, or the account is disabled. Verify `HYPERCLOUD_USERNAME`/`HYPERCLOUD_PASSWORD` are exported in
the shell running Terraform (`env | grep HYPERCLOUD_` — but do not paste that
output anywhere with the password visible). Test the credentials against the
dashboard.

**Works interactively, fails in CI** — the CI job is missing the environment
variables, or a masked variable was configured with a trailing newline.

**"HyperCloud authentication expired and reauthentication failed"** — the
credentials worked when the run started and stopped working during it. The
provider refreshes tokens automatically and retries once on a 401, so this is
not token expiry: the password was rotated, or the account was disabled,
mid-run.

### Authentication is not authorisation

These are different failures with different fixes, and the provider reports
them differently:

- **"Authentication to HyperCloud failed"** — HyperCloud does not accept who you
  say you are. Fix the credentials.
- **"Permission denied while …"** — HyperCloud accepts who you are, and will not
  let that account do this. The credentials are fine; the account needs rights
  on that object, or the object belongs to a group it cannot administer. Ask
  your administrator — changing the password will not help.

## TLS certificate errors

**"Unable to verify the HyperCloud TLS certificate"** — the underlying TLS
error is quoted at the bottom of the message and tells you which of these it is:

- `x509: certificate signed by unknown authority` — the cluster uses a private
  CA or a self-signed certificate. The right fix is adding the CA to the trust
  store of the machine running Terraform. For an isolated lab only, set
  `HYPERCLOUD_INSECURE_SKIP_VERIFY=true` — never for production
  ([why](authentication.md#tls)).
- `x509: certificate is valid for X, not Y` — you are reaching the API through a
  name the certificate does not cover. Use the hostname the certificate was
  issued for. Disabling verification would hide a real mismatch.

Note that this is reported the first time the provider contacts the API, which
is during a data source read or a resource operation — not at provider
configuration. The message names whichever operation tripped over it; the fix is
the same regardless of which one that was.

## Endpoint problems

**"Invalid HyperCloud API endpoint"** — the endpoint has a typo or an
unsupported scheme. Valid forms: `https://host`, `host` (https assumed),
`https://host:8443`, `https://host/prefix`. Do not include the `/manifold-api`
path; the provider appends it.

Credentials embedded in the URL (`https://user:pass@host`) are **rejected**.
They would end up in debug logs and in error messages. Use the `username` and
`password` arguments, or the `HYPERCLOUD_*` environment variables.

**"Cannot reach the HyperCloud API"** — wrong host/port, or a firewall between
you and the Manifold API. Confirm with
`curl -sk https://<endpoint>/manifold-api/v2` from the same machine.

**Status 302 in an API error** — the endpoint redirects (e.g. an HTTP → HTTPS
redirector or a login portal). The provider intentionally does not follow
redirects; point `endpoint` at the real API host.

## Permission denied

**"Permission denied while …"** — the account lacks rights for that object.
Collection data sources return only what the account can see, so a "missing"
template or network is often a permissions issue rather than an outage. If an
object you know exists is absent from a data source result, suspect visibility
before you suspect a typo.

## Names, IDs, and lookups

### Names are matched exactly

HyperCloud name matching is exact. `SoftIron Systems`, `softiron systems` and
`SoftIron Systems ` (trailing space) are three different lookups, and only one
of them finds the group.

The provider knows this is the most common way a lookup fails, so it says which
kind of difference it found rather than leaving you to compare two strings that
look identical:

```text
Summary: No group named "softiron systems"
Detail : A group named "SoftIron Systems" exists; it differs from the requested
         name only in capitalisation. Group names are matched exactly.
```

It also detects leading and trailing whitespace, differences in internal
spacing, and likely misspellings:

```text
Summary: No group named "SoftIron Sytems"
Detail : Did you mean "SoftIron Systems"?
```

A suggestion is only ever a suggestion. The provider will not silently use a
name you did not write — Terraform always operates on exactly the infrastructure
you named. If no visible object is close enough, no suggestion is offered at
all, because a wrong guess would send you to check something unrelated.

If the object exists but is not listed among the visible ones, the account
cannot see it. That is a permissions problem, not a spelling one.

### Names are not unique; IDs are

A name is a mutable label and two objects can share one. When a `hypercloud_group`
lookup matches more than one group, the provider lists the IDs that
distinguish them and asks you to pick:

```text
Summary: Multiple groups named "platform"

Detail: 2 groups named "platform" are visible to this account. Name-based
lookup must identify exactly one group, so it cannot choose between them.

Set "id" to one of these instead of "name":

  platform (ID: 100)
  platform (ID: 207)
```

**`one(...)` fails: "must contain exactly one element"** — a collection data
source's name filter matched zero or multiple objects. Drop the filter, output
`id` and `name` to see the candidates, then pin the numeric ID or tighten
`name_regex`.

### Attributes that take an ID will not take a name

`template_id`, `group_id`, `datastore_id`, `network_id` and `image_id` all take
numeric HyperCloud IDs. Passing a name is the single most common first-time
mistake, and the provider says so when the ID does not resolve. Resolve a name
to an ID with a data source:

```hcl
data "hypercloud_group" "team" {
  name = "SoftIron Systems"
}

resource "hypercloud_vm" "app" {
  group_id = data.hypercloud_group.team.id
}
```

Unlike the collection data sources, `hypercloud_group` treats a lookup matching
zero or several groups as an error. A mistyped group name fails the plan instead
of silently leaving the VM ungrouped.

## Create failures

**"No template with ID N exists"** — `template_id` takes a numeric template ID.
List what the account can see with the `hypercloud_templates` data source.

**"Timed out waiting for VM \"web-01\" to become ready"** — HyperCloud accepted
the request and the VM did not settle before the timeout. The message names the
VM's last observed state, which is the useful part: a VM stuck in `PENDING` is
waiting for a host, while one in `PROLOG` is waiting for storage. The VM exists
and its ID is in state, so check it in the dashboard before retrying. If builds
on this cluster are legitimately slow, raise `timeouts { create = "30m" }`.

**"VM \"web-01\" did not become ready"** (without "timed out") — the VM reached a
state it cannot leave, usually `FAILED`. This is *not* a timeout and raising the
timeout will not help. Commonly no host capacity, an unreachable image, or a
misconfigured network. Destroy it, or fix the cause and let the next apply
replace it.

**"Image did not become ready" / image readiness timeout** — usually a wrong or
unreachable `PATH` URL (the cluster, not your workstation, downloads it) or
insufficient datastore capacity. The failed image stays in state; destroy it
after fixing the cause. Check free space with `hypercloud_datastores`.

**"Cannot bring VM \"web-01\" to \"running\" from its current state"** — the VM is
mid-operation (cloning, deploying, shutting down) or has failed, and HyperCloud
has no transition from where it is to where you asked. Wait for it to settle and
re-run. If it is stuck in a failure state it needs attention in HyperCloud
first.

**Insufficient datastore capacity** — the API reports it (surfaced in the
error). Pick another datastore or free space; `enforce_capacity = true` makes
this fail fast at creation.

## Delete failures

**"Unable to delete network \"app-network\""** — HyperCloud refused the deletion
because something still depends on it: active leases, attached VMs, or images
referenced by running instances. The server's explanation, quoted in the
message, usually names what is holding it. Destroy the dependent VMs first. If
the dependency is expressed as a Terraform reference this ordering is automatic;
if not, destroy in two steps.

**"Timed out waiting for network \"app-network\" to be deleted"** — HyperCloud
accepted the delete but the provider could not confirm the object was gone
before the timeout. It deliberately keeps the resource in Terraform state, so
check whether the object still exists before retrying — the alternative would be
silently orphaning infrastructure. Slow storage back-ends can exceed the 5m
default; set `timeouts { delete = "15m" }`.

Deleting something that is already gone is not an error. The provider treats a
404 on delete as a successful destroy.

## Plan noise

**No-op plan shows changes** — expected only when something changed
externally (rename, power state) — that is drift detection working. A diff on
every plan with no external changes is a bug; capture the plan output and
report it.

**Plan after import proposes replacement** — configuration mismatch on a
replacement-forcing attribute. Do not apply; see the
[import guide](importing-existing-resources.md).

## Import problems

**"Invalid VM import ID"** — every resource in this provider imports by numeric
HyperCloud ID, not by name or a compound path. The message shows the exact
command:

```bash
terraform import hypercloud_vm.web 482
```

Find the ID in the dashboard, or with the matching data source.

**"Terraform state holds an unusable network ID"** — the ID recorded in state is
not numeric. You did not cause this by editing your configuration: state was
hand-edited, or written by a different provider version. The message gives the
`terraform state rm` and `terraform import` commands to recover.

## Rate limiting and flaky networks

**"HyperCloud is rate limiting requests"** — the cluster returned 429. Terraform
issues requests in parallel by default, so the usual fix is to lower parallelism
(`terraform apply -parallelism=5`) or space out concurrent runs against the same
cluster.

The provider tolerates several consecutive 429/5xx/transport errors during long
waits, and fails one-shot calls immediately (retrying non-idempotent creates
automatically would risk duplicates).

**"HyperCloud does not support …"** — a 405. The endpoint exists on your
cluster but does not accept the method the provider used, which means the
provider and your HyperCloud release disagree about the API. Nothing in your
configuration caused it. The message quotes the exact request and, when the
server sends an `Allow` header, the methods the endpoint does accept.

Confirm it directly, and check `Allow` in the response:

```bash
curl -sS -i -X DELETE -H "Authorization: Bearer $TOKEN" \
  https://<endpoint>/manifold-api/v3-preview/cloud/security-group/<id>
```

Report it with your provider version and the cluster version from the
`hypercloud_system_version` data source. Until it is resolved the operation has
to be done outside Terraform; if it was a delete, follow up with
`terraform state rm` so Terraform stops tracking the object.

**"HyperCloud failed while …"** — a 5xx. This is a server-side failure, not
something in your configuration. The status, HyperCloud's message and its error
code are all preserved in the diagnostic; the cluster's own logs for that
request will have more. Retry before investigating — 502s and 503s are often
transient.

## Getting logs — safely

```bash
TF_LOG=debug TF_LOG_PATH=tf-debug.log terraform apply
```

Provider debug logs include endpoints, object IDs, and states, and are
designed not to contain passwords or tokens. Terraform core and HTTP layers
may still log request metadata, so **before sharing a log**: search it for
your password, `Authorization`, and any hostname you consider internal, and
redact them. Share `tf-debug.log` excerpts, not full state files. Never share
`terraform.tfstate` — it can contain everything you put in `context` and
`template` bodies.
