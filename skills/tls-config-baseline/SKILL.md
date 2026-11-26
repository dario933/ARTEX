---
name: tls-config-baseline
description: "Invoke this skill when a target's transport and browser-facing configuration must be graded rather than guessed: TLS protocol and cipher posture, certificate chain, HSTS and security headers, cookie flags, CORS policy, and the exposure triage that separates real risk from scanner noise."
---

# TLS and Browser-Facing Configuration Baseline

Configuration findings are cheap to produce and easy to overstate. This skill exists to grade them with evidence and to keep scanner output out of the report unless a concrete consequence is shown.

## Boundaries

- Read-only: protocol negotiation, header inspection and configuration probes only. No cipher downgrade against live users, no SSLv3/RC4 volume tests beyond one handshake, no load.
- One host, one port per probe; batch scans only when the program allows automated scanning.
- A missing header is not a finding by itself. The finding needs a consequence: a working frame, a leaked referrer, a stolen cookie over plaintext, an API reachable cross-origin.

## Probe set

### Transport

- [ ] `testssl.sh --quiet --severity MEDIUM <host>` (or `nmap --script ssl-enum-ciphers,ssl-cert -p 443 <host>`) for: protocol versions, cipher list, forward secrecy, certificate chain and validity, key size, signature algorithm.
- [ ] Certificate: correct hostnames (SANs), chain to a public root, no internal names, expiry window, CT mismatch.
- [ ] HTTP → HTTPS: does plaintext serve content, redirect, or leak cookies before the redirect.
- [ ] HSTS: present, `max-age`, `includeSubDomains`, `preload`; served over HTTPS only.

### Headers and policy

- [ ] `Content-Security-Policy`: absent, `unsafe-inline`, `unsafe-eval`, wildcard sources, missing `object-src`/`base-uri`/`frame-ancestors`.
- [ ] `X-Frame-Options` / `frame-ancestors`: which origin can frame the app — verify by loading a frame, do not just read the header.
- [ ] `X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy`: missing = note, exploitable combination = finding.
- [ ] CORS: `Access-Control-Allow-Origin` reflection of arbitrary Origin, `*` together with credentials, preflight that reflects `Access-Control-Request-Headers`, and whether an authenticated cross-origin read actually returns data.
- [ ] Cache policy on authenticated responses: `Cache-Control`, `Vary`, `Pragma`; a shared cache storing user data is a finding.

### Cookies (cross-check with web-authz-session)

- [ ] `Secure` missing on a session cookie, `HttpOnly` missing where XSS is reachable, `SameSite=None` without cause, over-broad `Domain`.

### Exposure triage

- [ ] Directory listing, debug endpoints (`/health`, `/status`, `/metrics`, `/debug`, `/.env`, `/config.json`, source maps), stack traces in errors, default pages, exposed admin panels, verbose server headers.
- [ ] For each: what does it actually disclose — versions only, configuration values, secrets, or user data.

## Evidence standard

Each configuration finding states: host/port, the exact request or probe command, the exact response excerpt, and the consequence in one sentence. Grading rule: missing header with a demonstrated exploit path = medium or above; missing header with no path = low or informational, and say so plainly. Never convert a scanner severity into a reported finding without the manual confirmation above.
