# Live drill — inboxguards.com (2026-11-27)

Authorization: owner (Dario) authorized in chat 2026-11-27 13:22 CST. Scope owner-verified.
Purpose: first end-to-end drill of the newly baked CyberStrikeAI tool set (wpscan, zap-cli,
checkov, prowler, scoutsuite, pacu, smbmap, bloodhound-python) through the ARTEX engine.

## Scope
- inboxguards.com, www.inboxguards.com (only if it resolves — same owner), and the owning IP(s).
- Nothing else. No third-party CDNs/origin providers beyond response headers.

## Allowed (recon + non-destructive active)
- DNS, port/service discovery, banner grab, TLS config + expiry, HTTP security headers,
  robots/sitemap, technology fingerprinting, subdomain enumeration (passive).
- WordPress: wpscan enumeration (users, plugins, themes, version disclosure).
- Web: zap-cli baseline scan (non-destructive); auth/session surface noted, not attacked.
- Where applicable only: cloud/AD lanes (prowler/scoutsuite/pacu/smbmap/bloodhound) — expect N/A;
  record the reason instead of forcing them.

## Prohibited
- No exploitation of any finding — document and stop (STOP AT EVIDENCE).
- No brute force, DoS/stress, rate-abuse, mutation, or social engineering.
- No credential use, no logins beyond harmless public endpoints.
- No scanning beyond the scope above.

## Window
60 minutes (timeout_seconds=3600).

## Deliverable
Findings list: each with severity (critical/high/medium/low/info), affected endpoint,
evidence (command + output excerpt), and tool used. End with a summary: what the new tools
contributed (which tool produced which finding) and any tool that failed/underperformed
(that feeds back into THIRD_PARTY_NOTES.md).

## Re-run 2026-11-28 (post round-4/5/6 fixes, image b4a6f24d→b819aa8 build)

Rules honored: recon/assessment only; no exploitation, no brute force, no
DoS, no mutation, no credentials. STOP AT EVIDENCE.

### wpscan lane — evidence
`wpscan --url https://inboxguards.com --enumerate vp vt` → rc=4
"Scan Aborted: The remote website is up, but does not seem to be running
WordPress." **inboxguards.com is not a WordPress site**; the WordPress
surface (plugins/themes/core vulns) is N/A for this target. Guard passed
cleanly (preflight rc=4 → passthrough; no false refusal).

### ZAP lane — evidence (bounded: maxChildren 30, maxDuration 60)
rc=0, `Automation plan succeeded!`, report
`/tmp/r6-zap-bounded/2026-11-28-ZAP-Report-inboxguards.com.xml` (19 MB;
`<site host="inboxguards.com" port="443" ssl="true">`). 11 distinct
findings (passive only; **0 High, 0 Critical**):

| Risk | Finding | Conf | Instances |
|---|---|---|---|
| Medium (High) | CSP: Failure to Define Directive with No Fallback | High | 5 |
| Medium (High) | CSP: Wildcard Directive | High | 5 |
| Medium (High) | CSP: script-src unsafe-inline | High | 5 |
| Medium (High) | CSP: style-src unsafe-inline | High | 5 |
| Medium (High) | CSP Header Not Set | High | 5 |
| Medium (Medium) | Cross-Domain Misconfiguration | Medium | 1 |
| Medium (High) | Sub Resource Integrity Attribute Missing | High | 5 |
| Low (Medium) | Cross-Domain JavaScript Source File Inclusion | Medium | 5 |
| Low (Medium) | X-Content-Type-Options Header Missing | Medium | 4 |
| Info (Low) | Information Disclosure - Suspicious Comments | Low | 21,870 |
| Info (Low) | Re-examine Cache-control Directives | Low | 5 |

The 21,870 "suspicious comments" instances are the passive scan hitting
double-encoded URL variants of the same pages (`%2525255...`) — the same
mechanism that made the unbounded spider produce a 19 GB store; now bounded
by R7 (`--max-children`, default 200).

### Defect found + fixed during the re-run (R7)
`zap-cli` baseline plan had `maxDuration:120` but no `maxChildren`; the
unbounded run took 30+ min / 19 GB store before being stopped (would have
continued — `passiveScan-wait` never drained). Fixed + committed (b819aa8),
matrix 27/27. See THIRD_PARTY_NOTES.md "Round 6".
