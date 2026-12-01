---
name: wordpress-recon
description: Invoke this skill when the target is a WordPress site (wp-login.php, wp-content, wp-json) or when WordPress coverage must be added to a web assessment.
---

# WordPress Recon and CVE Mapping

Under an **authorized** engagement, identify the WordPress install, enumerate its
core/theme/plugin versions, and map every version against the baked wordfence CVE
set. The CVE templates are already in `NUCLEI_TEMPLATES_DIR` under
`wordpress/` (89k templates with version-aware matchers); this skill is the
procedure around them, not another scanner.

## Boundaries (violation means out of scope)

| Scope | Allowed | Prohibited |
|---|---|---|
| Fingerprinting | GET requests to public endpoints (`/wp-login.php`, `/feed/`, `/wp-json/`, generator/CSS/JS version strings) | Brute force, password guessing, mass user enumeration via error-oracle flooding |
| CVE mapping | nuclei wordfence templates against discovered versions | Running exploitation templates or PoC payloads beyond what a template's own matcher requests; no post-auth testing without explicit operator credentials |
| Reporting | Exact component + version + CVE id + CVSS from the template metadata | Claiming "no vulnerabilities" — an empty match means *no known CVE for the versions seen*, state that |

## Phase 1: confirm WordPress

Fast exits, in order:
1. `GET /wp-login.php` (200/301) and/or `wp-content/` in the homepage HTML.
2. `wp-json/wp/v2/` presence → REST API enabled; note `?rest_route=/wp/v2/users` (user list) as an exposure finding, do not enumerate beyond the first page.
3. Generator meta, theme/plugin CSS/JS version strings — record them; wordfence matchers also read `version_by_generator`, `version_by_js`, `version_by_css`.

## Phase 2: enumerate components and versions

1. Plugin list: `GET /` → all `wp-content/plugins/<slug>/` paths; each plugin's `readme.txt` or `plugin.php?ver=` or the bundled JS version.
2. Theme: `wp-content/themes/<slug>/` + child theme.
3. Core: generator string, `wp-includes/js/wp-emoji-release.min.js?ver=<core>` (this is the reliable core version), `/?rest_route=/wp/v2/` server header.
4. `/?feed=commentsrss2`, `xmlrpc.php` existence (methodCall surface) — record, do not call.

Write the inventory (component, slug, version, evidence URL) to the work dir.

## Phase 3: CVE mapping with nuclei (the wordfence set)

Run the wordfence templates against the fingerprinted versions. The set is
tag-filterable — prefer narrowing over the raw 89k:

```
nuclei -u <target> -tags wordpress -severity high,medium,low -rl 50 -t "$NUCLEI_TEMPLATES_DIR/wordpress"
```

- For a **known** component list (Phase 2), run per-component:
  `nuclei -u <target> -t "$NUCLEI_TEMPLATES_DIR/wordpress" -tags <plugin-slug>` —
  the plugin slug tag is present in every template's metadata.
- Keep `-duc` on: the set is baked and frozen; no public download.
- A match = component version is within the vulnerable range. Quote the template
  `cve-id`, `cvss-score`, and the version bound (`<= X`) in the report.
- No match = "no known CVE for the versions observed (wordfence set
  <commit-date>)" — never "no vulnerabilities".

## Phase 4: exposure notes (no exploitation)

Record only, each with evidence: `xmlrpc.php` enabled, REST users endpoint
open, debug (`wp_DEBUG` trace on a page, `?e=1`), backup file presence
(`.git`, `wp-config.php.bak`, `debug.log`), directory listing on `wp-content/uploads/`.
Each is an independent finding; none may be used to attempt login or privilege escalation.

## Phase 5: wpscan (baked) — vuln + user enumeration

wpscan is the purpose-built WordPress scanner (baked, `wpscan --version` → 3.8.28).
Use it alongside nuclei wordfence: nuclei wordfence gives you CVE mapping from
fingerprinted versions; wpscan actively probes for unauthenticated vulns, enumerates
users and plugins, and can check for known exploitable plugin/theme issues. The
baked wrapper dry-parses your arguments against the binary's OWN parser before any
scan, so a flag 3.8.28 does not accept is rejected immediately with wpscan's exact
error text — correct it from that message, don't guess flags. Guard v9c:
the preflight runs in the caller's real CWD with a throwaway HOME, rewrites
`--url` to a dead loopback host (`http://127.0.0.1:1`), swaps non-empty
path-writing options (`-o`/`--output`, `--cookie-jar`, `--cache-dir`) in place
to temp targets, inserts containment flags (`--output`, `--cookie-jar`,
`--cache-dir`, `--proxy http://127.0.0.1:1`) before any `--` terminator, and
refuses dangling value-requiring flags, so preflight can neither hit the
network nor modify your report files; on a clean parse the real binary runs
with your unmodified argv, HOME, and CWD.

- Enumerate users and content (read-only, no auth). 3.8.28 enumerate specifiers
  (authoritative list: `wpscan --hh`): `u` user IDs (range, e.g. `u1-10`), `ap` all
  plugins, `vp` vulnerable plugins, `vt`/`at`/`t` themes, `tt` timthumbs, `cb` config
  backups, `dbe` db exports, `m` media (range):
  ```
  wpscan --url <target> -e u1-10,ap,vt --request-timeout 30 --max-scan-duration 600
  ```
- Plugin/theme vulnerability checks are part of the `vp`/`vt` enumeration above,
  but the **vulnerability data (CVE cross-reference) is pulled live from the
  WPVulnDB and requires a token**: add `--api-token <TOKEN>` (or set
  `WPSCAN_API_TOKEN`). Without a token, `vp`/`vt` list the plugin/theme and its
  version but will not resolve the CVE — in that case rely on the nuclei wordfence
  CVE mapping for the vuln claim. 3.8.28 has **no** separate `--plugins_vulns` flag
  — do not add one.
- Auth: be precise about what each flag does.
  - `--http-auth <user>:<pass>` sets **HTTP Basic** auth on every request. It is for
    sites behind a Basic-auth challenge — it is **not** a WordPress `wp-login.php`
    application login and does not by itself unlock admin-panel checks.
  - A **logged-in WordPress session** is done with `--cookie-string '<session
    cookies>'` (copied from an operator-authorized, in-scope session). That is what
    actually unlocks the authenticated scan surface.
  - `-u`/`-p` are **not** auth flags in 3.8.28 — and `-u` is **not any flag**:
    there is no short form for the URL (`--url` is the only URL flag; the real
    binary rejects `-u` with "invalid option", and the guard's dry parse rejects
    it before any network), and there is no `-p`. Use the two forms above.
- Boundary: wpscan's default is a *light* passive+active probe. Do **not** run
  `--attack` or wordlist-based brute force — that is out of scope for recon. If an
  authenticated or brute-force check is genuinely required, it needs its own scope
  approval and a rate cap; record the attempt count.
- A wpscan match (CVE id + affected version) is reported the same way as a nuclei
  match: component, version + evidence, CVE id, CVSS. Cross-check wpscan's finding
  against the wordfence nuclei result — if both flag the same CVE, that is a
  high-confidence finding; if only one does, quote which and why the other may have
  missed it (version bound, detection method).

## Gates

A finding is reported only with: component, version + evidence URL, CVE id (or
"exposure: <name>"), CVSS, and the template/report line that produced it.
Anything requiring authentication to verify is recorded as *suspected*, not found.
