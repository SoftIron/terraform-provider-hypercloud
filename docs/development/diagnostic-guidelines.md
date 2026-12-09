# Diagnostic guidelines

Every error this provider produces is read by someone whose apply just failed.
They are not reading it out of curiosity — they are trying to find out what to
change. These are the rules the provider's diagnostics follow, and the standard
new ones are held to.

The test for any diagnostic is one question:

> If a competent infrastructure engineer made a reasonable mistake here, does
> this message tell them what actually went wrong and what to do next?

"Technically accurate" is not the standard. `404 Not Found` is accurate.

## Shape

A diagnostic has a **summary** (the bold line Terraform prints) and a **detail**
(the paragraphs underneath).

### Summary: short, specific, names the thing

Good:

```text
No network named "backend-prd"
Permission denied while reading network "production"
Timed out waiting for VM "web-01" to become ready
```

Bad:

```text
Network lookup failed          ← which network? failed how?
Error reading data source      ← which data source?
API request failed             ← says only that something happened
```

A summary that names neither an operation nor a piece of infrastructure is
caught by `TestDiagnosticSummariesCarryContext`.

### Detail: three things, in this order

1. **What the provider tried.** Name the operation and the object.
2. **What prevented it.** The specific condition, in operational terms.
3. **What the user can do next.** A concrete action, with syntax where it helps.

Then, and only then, the underlying technical detail — the server's own words,
the TLS error, the parse failure. Supplementary, never a substitute.

```text
The certificate presented by the HyperCloud API could not be verified by this
system while reading network "frontend" (ID 42).

Install the cluster's CA certificate into the trust store of the machine
running Terraform. For an isolated lab environment only, insecure_skip_verify
= true bypasses the check — do not use it against a production cluster.

TLS error:
  x509: certificate signed by unknown authority
```

## Speak about infrastructure, not about the provider

The user configured a VM. They did not configure a plan modifier.

| Instead of                                     | Say                                                            |
| ---------------------------------------------- | -------------------------------------------------------------- |
| `Attribute path "name" contained a null value` | `The VM name is required.`                                      |
| `Unexpected null computed value after Create`  | `HyperCloud returned a VM without an ID, so the provider cannot track it.` |
| `strconv.Atoi: parsing "web-01"`               | `HyperCloud VM imports use the numeric VM ID.`                  |
| `context deadline exceeded`                    | `The VM remained in PENDING until the 20-minute timeout expired.` |

Terraform vocabulary is allowed when the condition genuinely *is* about
Terraform — state drift, import, replacement. Even then, lead with the
infrastructure consequence.

`TestDiagnosticTextAvoidsFrameworkJargon` enforces the obvious cases.

## Never pass a raw error through

```go
// No.
resp.Diagnostics.AddError("Unable to read network", err.Error())
```

This produces `hypercloud API GET v3-preview/cloud/network/42: status 403: ...`
— an internal API path, an HTTP status, and no indication of what to do. It is
also identical for every failure mode, so a permission problem and a server
outage read the same.

```go
// Yes.
apiError(&resp.Diagnostics, "reading", ref("network", name, id), err)
```

`apiError` classifies the failure and renders the right explanation, keeping the
server's own message as a quoted block. `TestNoDiagnosticDetailIsARawError`
enforces this.

## Distinguish what the API distinguishes

These mean different things and need different messages:

| Status | Meaning to the user                                              |
| ------ | ---------------------------------------------------------------- |
| 401    | The credentials were not accepted. Check username/password.       |
| 401 after a working session | The credentials stopped working mid-run — rotated, revoked, disabled. |
| 403    | The credentials were accepted. The account lacks permission.       |
| 404 during Read of a tracked resource | It was deleted outside Terraform. Not an error. |
| 404 during a lookup | The ID or name does not exist or is not visible.          |
| 404 during Delete | Already gone. That is a successful destroy.                  |
| 405    | The endpoint exists but does not offer that method. The provider and the cluster disagree about the API — not a configuration problem. |
| 409    | Something depends on it, or it is locked.                         |
| 429    | Rate limited. Retry, consider lowering parallelism.               |
| 5xx    | HyperCloud failed. Not the user's fault; do not imply it is.      |

The `client.Is*` predicates exist so a call site never has to compare status
codes itself.

405 is worth calling out because it is the one 4xx that is *not* the user's
fault. It is tempting to fold it in with 400 as "the server refused the
request", but a 405 means the address matched a route and the verb did not:
nothing in the configuration caused it and nothing they change will fix it.
Telling someone to look at their `.tf` file for a 405 sends them hunting for a
problem that is not there. Preserve the `Allow` header when the server sends
one — it is the only part of a 405 that says what the endpoint *does* offer.

## Name resolution: explain before guessing

When a name lookup fails, the provider usually already knows why. In order of
preference:

1. **State a fact.** The name differs only in capitalisation, surrounding
   whitespace, or internal spacing. Say so outright — the listed name looks
   identical to the reader, and without this they conclude the provider is
   broken.
2. **Offer a guess.** A close spelling, as a question: `Did you mean "..."?`
3. **Say nothing.** No remotely similar object exists.

```text
Summary: No group named "softiron systems"
Detail : A group named "SoftIron Systems" exists; it differs from the requested
         name only in capitalisation. Group names are matched exactly.
```

Rules for suggestions:

- **A wrong suggestion is worse than none.** It sends the operator to check
  infrastructure that was never involved. The threshold is conservative: at most
  3 edits, and at most a third of the name's length.
- **Never act on a suggestion.** Terraform operates on exactly the infrastructure
  the user named. `Did you mean "SoftIron Systems"?` — never silently use it.
- **Operate on runes**, so non-ASCII names are measured fairly.
- **Break ties deterministically**, so the same mistake gets the same advice on
  every run regardless of API ordering.

## Stay readable on a large cluster

A diagnostic listing 400 networks is unreadable and buries the line that
matters.

- Cap candidate lists (`maxListedNames`, currently 15).
- Sort predictably.
- Put the likely match **first**, so truncation cannot drop it.
- State the omitted count: `... and 27 more`.
- Never dump a whole API response or a large JSON object.

## Timeouts

A timeout has to answer "is my VM still there?" and "should I wait longer?".

```text
Summary: Timed out waiting for VM "web-01" to become ready

Detail: HyperCloud accepted the request, but VM "web-01" (ID 482) did not
become ready before the 20m0s timeout expired. Its last observed state was
PENDING.

The VM may still exist in HyperCloud and may still be working. Check its
current state before retrying.

If the operation legitimately takes this long on this cluster, raise the
timeout:

  timeouts {
    create = "40m0s"
  }
```

A wait that failed for a reason *other* than the clock is not a timeout, and
must not be reported as one — telling someone to raise a timeout that was never
the problem wastes an hour.

## Destroy

Delete is where a vague message does the most damage, because the user has to
decide whether the object still exists.

- If deletion was refused, say what is holding it.
- If deletion could not be **confirmed**, say exactly that, and say the resource
  was kept in state deliberately.
- Never claim something the provider cannot substantiate. "The VM was deleted"
  is a claim; "HyperCloud accepted the delete request but the provider could not
  confirm it completed" is a fact.

## Warnings

Held to the same standard as errors. A warning must say what happened, whether
Terraform continued, what the consequence may be, and whether the user should
act.

If the honest answer is "the infrastructure may not match what you asked for",
that is usually an **error**, not a warning. The security group commit path is
the worked example: a failed commit means VMs are still enforcing the old rules,
so it fails the apply rather than warning about it.

## Secrets

Never, under any circumstances, in any diagnostic:

- passwords, tokens, `Authorization` headers, Basic auth blobs, refresh tokens
- raw request bodies that might carry credentials
- whole config or client structs formatted with `%v`

The client redacts credential-shaped text from server responses
(`sanitizeErrorText`), endpoints carrying embedded credentials are refused at
construction, and `TestDiagnosticsNeverLeakCredentials` and
`TestNoDiagnosticFormatsWholeConfigStructs` guard the rest.

## When the provider genuinely does not know

Do not invent a friendly explanation. Say what operation failed, on which
object, preserve the server's message, and make clear it may be server-side.

An honest "the provider could not complete X, and the failure did not match any
condition it knows how to explain" is more useful than a confident guess that
sends someone down the wrong path.

## Adding a diagnostic

1. Use the helpers in [`internal/provider/diagnostics.go`](../../internal/provider/diagnostics.go)
   — `apiError`, `waitFailure`, `deleteBlocked`, `notFoundByName`,
   `invalidImportID`, `corruptStateID`, `providerNotConfigured`.
2. If none fits, write the text inline, following the shape above.
3. **Test the rendered text**, not `diags.HasError()`. Assert the summary, the
   key phrase in the detail, and the absence of anything secret.
4. Run `go test ./internal/provider/` — the quality tests will tell you if the
   new diagnostic falls below the bar.
