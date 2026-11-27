---
name: web-authz-session
description: "Invoke this skill when a web application's login, session, OTP or role boundary is in scope and the question is whether authorization actually holds: session-token handling, cookie flags, IDOR/BOLA on UI and JSON endpoints, OTP and rate-limit abuse, mass-assignment privilege escalation, and multi-step workflow bypass."
---

# Web Session and Authorization Testing

Use this when a target has real users, sessions or roles and the finding to prove is an authorization gap — not a scanner hit. An access-control finding exists only once a second account or role has demonstrated the boundary is broken; a request that merely returns data is a lead until the ownership difference is shown.

## Boundaries

- Two accounts minimum: one victim (yours), one attacker (yours). Never touch another real user's data to prove IDOR — if the victim record is somebody else's, stop at proving the object exists and that you can address it.
- OTP and brute-force tests: cap attempts at the program's impact budget, never enough to lock out a real user. If a lockout exists, record the threshold, do not sit on it.
- No session or token harvested from a real user. Your own sessions only.
- Every finding carries the exact request pair: attacker request, attacker response, plus the victim-side proof that the object belongs to a different principal.

## Checklist

### Sessions and tokens

- [ ] Where is state kept: cookie, `Authorization` header, localStorage, signed URL, server session id.
- [ ] Cookie flags on every auth cookie: `Secure`, `HttpOnly`, `SameSite`, `Domain` scope, `Path` scope, lifetime.
- [ ] Session fixation: set a session id before login, log in, check whether the id rotates.
- [ ] Logout and password change: does the old token still work (server-side invalidation)?
- [ ] Token placement in URLs, Referer leakage, tokens in logs or error pages.
- [ ] JWT specifics are covered by `api-security`; here only check that the *web* flow does not bypass them (e.g. a session cookie minted from an unverified token claim).

### Authorization (IDOR / BOLA / BFLA)

- [ ] Enumerate object identifiers in the UI and in XHR/fetch traffic: numeric ids, UUIDs, slugs, `?id=`, nested resources.
- [ ] With the attacker account, request the victim's object by id on each verb: GET, HEAD, PUT/PATCH, DELETE.
- [ ] Compare responses: full data, partial data, error text, status code, timing. A 403 with victim data in the body is still a finding.
- [ ] Function-level: call admin-only routes and methods with the low-privilege token (`/api/admin/*`, `POST` vs `GET` on the same path).
- [ ] Batch and export endpoints often skip per-object checks — test list, count, search, export, report.
- [ ] Re-check after role downgrade: token issued as admin, then demoted — does it still act as admin.

### OTP, email verification, password reset

- [ ] Code length, alphabet, expiry, single-use, binding to the account (does a code for A work for B?).
- [ ] Attempt limit per code and per account; what resets it (new session, new code, IP change).
- [ ] Enumeration: does "user exists" leak through response text, status or timing on login, register, reset.
- [ ] Reset-token handling: predictability, expiry, reuse, token-in-URL, host-header poisoning of reset links.

### Workflow and mass assignment

- [ ] Multi-step flows: skip a step, replay a completed step, swap the order, replay an old step with new state.
- [ ] Mass assignment: add fields the UI never sends (`role`, `is_admin`, `verified`, `plan`, `owner_id`, `credits`) to a legitimate update call.
- [ ] Payment/quota logic: negative quantities, currency swap, coupon reuse, rounding, race on a single-use code.

### ZAP baseline scan (baked, `zap.sh`)

ZAP (OWASP ZAP, baked as `zap.sh`, standalone zip on the image's Java 17) is the
automation layer for the checklist above, not a replacement for it: a ZAP finding is a
lead until the two-account proof in this skill's evidence standard is produced.

- Baseline pass (non-destructive, the intended first move): spider the in-scope app,
  then a baseline active scan. Run headless with a bounded budget:
  ```
  zap.sh -cmd -daemon -port 8090 -hostbind 127.0.0.1          # start the API
  # then via the API or zap-cli equivalent:
  #   spider -> baseline scan -> stop
  ```
  In practice prefer the built-in one-shot baseline against the scope:
  ```
  timeout 1800 zap.sh -cmd -quickscan <http://in-scope-target>
  ```
  `-quickscan` = passive scan + baseline active scan + context setup, one command.
- Keep the scope tight: only in-scope hosts, only in-scope paths. ZAP does not
  enforce scope by itself — out-of-scope hosts it reaches become your scope problem.
- Authenticated testing with ZAP needs a logged-in context (a session cookie for
  *your* test account). No harvested real-user sessions — that violates this skill's
  boundaries. If the baseline (unauthenticated) pass finds the auth-boundary issues,
  that is enough to write the finding; the authenticated pass is for confirming
  function-level authorization, done per the IDOR/BOLA checklist by hand.
- Rate: ZAP's default active-scan rate is aggressive for production; on a live
  client app, cap it (`-conf api.key` is unrelated — use the scanner timing config or
  just `-quickscan` for the baseline and reserve full active scans for the agreed
  window). Quote the ZAP version and the report path in the evidence.
- `zap.sh -h` prints the full option set; the daemon mode `-daemon -port 8090`
  exposes the JSON API at `http://127.0.0.1:8090` for scripted baseline runs.

## Evidence standard

For each finding record: endpoint and verb, both principals, the request that proves the gap, the response that proves impact, and whether data was read or only addressed. State explicitly what was **not** proven. Severity follows the adversarial gate in your system prompt; "unauthenticated write to a shared entity" outranks "internal id guessable".
