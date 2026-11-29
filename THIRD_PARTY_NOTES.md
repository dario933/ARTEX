# Third-Party Tool Notes

Attribution, licenses, and provenance for third-party tools baked into the ARTEX image.
External-facing docs stay capability-level (no tool names) per Dario's IP rule; this file
is internal bookkeeping for the bake itself.

## CyberStrikeAI tool merge (2026-11-27)

Tool parameter knowledge and the missing binaries were borrowed from the open-source
**`Sycun/CyberStrikeAI`** fork (Apache-2.0), pinned at commit
`b3a9ed78916697c38c184f0f456fe41870656ffa` (2026-11-26). What was taken: the tool
catalog's parameter schemas (mirrored into the English SKILL.md playbooks) and the
binaries ARTEX did not already bake. What was **not** taken (per Dario): their
orchestrator prompt, the Pi agent runtime, the SQLite/React stack. Apache-2.0 permits
the borrow; attribution lives here and in the merge commit message. Never present these
tools as ARTEX's own.

## Baked tools, pins, and licenses (2026-11-27)

| Tool | Pin | Source | License | Notes |
|---|---|---|---|---|
| prowler | 5.52.0 | PyPI `prowler` | MIT | AWS/GCP/Azure posture; venv `/opt/pycloud` |
| scout-suite | 5.14.0 | PyPI `scoutsuite` (no hyphen — the hyphenated name is a dead/squatted slot) | Apache-2.0 (NCC Group) | CLI is `scout`; venv `/opt/pyiacc` |
| checkov | 3.4.11 | PyPI `checkov` | Apache-2.0 (Prisma) | IaC misconfig; venv `/opt/pyiacc` |
| pacu | 1.7.0 | PyPI `pacu` | Apache-2.0 (Ruber) | AWS misconfig; version flag is `--version` (the CyberStrikeAI YAML's `-V` does not exist); venv `/opt/pacu` |
| smbmap | 1.10.8 | PyPI `smbmap` | BSD-3-Clause | No `--version` flag; `pip show` is the version receipt |
| bloodhound | 1.9.0 | PyPI `bloodhound` (Dirk-jan Mollema et al.) | MIT | CLI is `bloodhound-python`; this is the **ingestor/collector**, not the BloodHound CE "jar" (no CE collector jar is published; the CE collector is the C# `SharpHound`, GPL-3.0, Windows-only) |
| wpscan | 3.8.28 | rubygems `wpscan` gem, sha256 `d076ce46…55fa7eb54` | GPL-2.0-or-later | Ruby 3.1.2 (bookworm base) + `ruby-dev` + build libs; 4.x needs Ruby ≥3.3 so 3.8.28 is the newest the base can run |
| ZAP | 2.17.0 | GitHub `zaproxy/zaproxy` release v2.17.0, `ZAP_2.17.0_Crossplatform.zip` sha256 `94c8f767…2d61fbff0` | ZAPL (OWASP) | Standalone zip, no bundled JRE — runs on the image's Java 17. **Deviates from the newer weekly D-2026-11-25 build, which requires Java 21** (the image has 17); 2.17.0 is the newest stable tag that runs on 17 |
| Gophish | 0.12.1 | GitHub `gophish/gophish` release v0.12.1, `gophish-v0.12.1-linux-64bit.zip` sha256 `44f598c1eeb72c3b08fa73d57049022d96cea2872283b87a73d21af78a2c6d47` (built 2026-11-28; release URL re-verified byte-identical against the pinned file) | MIT | Flat zip → `/opt/gophish`; no config/data shipped — runs only via the `phishctl` wrapper (loopback-bound, per-engagement SQLite, deny-by-default send gate). Raw binary not on PATH. v0.12.1 is the newest release tag |
| roadrecon | 2.0.0 | PyPI `roadrecon` (+ `roadlib==1.7.0`) (built 2026-11-28) | MIT | Entra ID recon (azgather/iggather/pimgather — the exact CISA AA26-237A recon); venv `/opt/p1venv` (image python 3.12). PyPI meta `roadtools==0.0.2` is a stale placeholder — the subpackages are the real pins |
| certipy-ad | 5.1.0 | PyPI `certipy-ad` (built 2026-11-28) | MIT | Read-only AD CS discovery via `certipy find`; venv `/opt/p1venv`. `forge`/`relay`/`req` (the attack side) are forbidden by the skill, not gated by code — the lane holds only the binary |

## Known gaps (not baked, and why)

- **Responder** — not in the image. The PyPI `responder` name is squatted/unmaintained;
  the real project (`SpiderLabs/Responder`) is Python-2-only and GPL-3.0, and the
  maintained `go-responder` fork ships no usable license for redistribution. It is a
  network **listener** (LLMNR/NBT-NS/MDNS), and where it is used it is used
  non-destructive, listen-only. Install per-engagement if a scope needs it; the
  `skills/ad-surface` playbook records it as a documented gap, not a capability.
- **az (Azure CLI) — baked 2026-11-28 (was a gap).** `az 2.93.0-1~bookworm`
  (amd64), self-contained .deb (bundles Python 3.14 under /opt/az, no apt deps,
  no conflict with image python3.12). Pin: SHA256
  `2ec5ed9e36f998752ea02c9a85a0e0c1cb215a8effb8c5da75d4d8dd00b7c57b` (amd64),
  `22dbcbb2e093673384a74b2b70e08a80d075742147036b35a4a79c65532a3e7fa` (arm64),
  both `azure-cli_2.93.0-1~bookworm`. Chain of trust verified 2026-11-28:
  Microsoft release key (primary fpr `BC52 8686 B50D 79E3 39D3 721C EB3E 94AD
  BE12 29CF`) Good signature on InRelease; Packages.gz hash matched the
  declared value before the .deb hash was taken from it. Build gate:
  `az version` must answer or the build fails. Coverage: installed + version
  receipt only — NO live-tenant receipt (no subscription owned); the brief's
  receipt-based-claims rule is not stretched.
- **garak NOT baked in the image (2026-11-28, design accepted by Yoshi).**
  The AI-systems lane runs from a dedicated host venv
  `~/tools/agentsec-vendors/garak-env` (editable install from the vendored
  checkout, pinned commit `a60b333a334702a391f26d8a17b1c85b44155d46`,
  banner `garak LLM vulnerability scanner v0.17.2.pre1`). Rationale: garak pulls torch (~2 GB) + transformers — wrong
  weight class for an 18.8 GB engagement image; the lane is agent-side by
  nature (it probes live LLM endpoints; target scope is enforced per
  engagement, and host egress is the normal path). Receipt: `garak --version`
  in the venv; no live-target receipt yet (needs Dario-named targets/keys).
- **kubectl** — still not baked (see `TARGET_CLASSES.md` notes; `dl.k8s.io` 404s).
- **BloodHound CE collector jar** — does not exist as a published artifact; the
  `bloodhound` pip package (ingestor) is what is baked. A CE graph build would need
  `SharpHound` on a Windows box, which is out of scope for this image.

## Verification receipts (2026-11-27, in-container on the pre-merge image python 3.12.16)

- `prowler --version` → `Prowler 5.52.0` (exit 0)
- `checkov -v` → `3.4.11` (exit 0)
- `scout -v` → `Scout Suite 5.14.0` (exit 0)
- `pacu --version` → `Pacu 1.7.0` (exit 0)
- `smbmap` → `pip show` `Version: 1.10.8`; `-h` prints usage (exit 0)
- `bloodhound-python -h` → prints usage (exit 0)
- `wpscan --version` → `Version 3.8.28` (exit 0)
- `zap.sh -h` → prints full option set (exit 0)

Final in-container receipts on the rebuilt image: see the merge commit / build log.

## Live-drill defects (2026-11-27, task #5 against inboxguards.com, owner-authorized)

Version-banner receipts (`--version` / `-h`) pass, but a real end-to-end run exposed two
tools that fail at *execution* time. The banner check is necessary, not sufficient — a
live drill is required before any tool is called "shipped".

1. **wpscan 3.8.28** — the defect is **recipe-level, not a one-flag model slip**
   (corrected from the first write-up, which blamed a hallucinated flag): the
   `skills/wordpress-recon/SKILL.md` Phase 5 recipe was written against the pre-3.0
   API. Verified `invalid option` in the baked 3.8.28 for `--useragents` (recipe),
   `--plugins_vulns` (recipe), `-e …up…` (`up` is not an enumerate specifier; the real
   set per `wpscan --hh`: `u` user-IDs with ranges, `ap`, `vp`, `vt`, `at`, `t`, `tt`,
   `cb`, `dbe`, `m`), and `-u/-p` auth (`-u` is the URL flag; auth is
   `--http-auth user:pass`). The worker followed the stale recipe and additionally
   hallucinated `--detection-timeout` (3.8.28 has `--detection-mode`),
   `--max-wp-threads` (not a flag), burning the lane. **Fixed 2026-11-27 (both parts):**
   (a) Phase 5 rewritten to real 3.8.28 flags with `wpscan --hh` named as the
   authoritative source; (b) `tools/wpscan` dry-parse guard — the wrapper re-runs the
   argument list through the binary's own optparse under `--hh` (parse only: no target
   requests, no vuln API calls, no WPVulnDB update) and fails fast (rc=2) with
   wpscan's exact error text, so a confabulated flag can never reach a real scan. A
   same-day peer review (Yoshi/OpenClaw via A2A, lane-work-artex-wpscan-guard)
   reproduced and fixed three real defects in the first draft, all re-verified:
   (i) wpscan prints `Scan Aborted: …` to **stdout** — the draft captured stderr only
   and would have shipped an empty diagnostic; (ii) the `--hh` preflight still honors
   `--output` and would truncate the caller's output file with 13,951B of help text —
   the guard now appends `--output /dev/null` (last-wins, verified) and the real run
   uses the original unmodified args; (iii) the build receipt asserted only a
   substring a broken state could also emit — it now asserts rc=2 plus the exact
   `invalid option` line (a missing binstub cannot satisfy that) and the valid case
   starts with `--url` so it exercises the wrapper's dry-parse branch, not the
   pass-through. The review also corrected the recipe: `--http-auth` is **HTTP Basic**
   auth (not a `wp-login.php` app login), a WordPress session goes via
   `--cookie-string`, and `vp`/`vt` vulnerability data requires `--api-token`
   (enumeration alone lists versions but does not resolve CVEs). Design note: the
   first guard draft was a hand-extracted allowlist and false-rejected `-e` (its
   `OptMultiChoices.new` registration is multi-line and missed the source regex); the
   dry-parse design is maintenance-free because the validator IS the installed binary
   — it cannot drift from an upgrade or lose optparse-only aliases (`--ua`, `--rua`,
   `--stealthy`) that the `--hh` render omits. Verified in-container (12 cases): valid
   recipe args pass through to a real scan; `--detection-timeout`, `--useragents`,
   `--plugins_vulns`, `-e up`, `-u/-p` each rejected rc=2 with the exact wpscan error;
   `--http-auth`/`--cookie-string` pass; user `--output` file untouched by the dry
   parse; `--` terminator, missing-URL, `@file` and negative-number tokens handled by
   optparse; `--version`/`--hh` pass through.
2. **ZAP 2.17.0 via `zap-cli`** — ZAP's default main proxy binds **8080**, and the ARTEX
   Go server in the same container already owns **8080** → `Failed to start the main
   proxy: java.net.BindException Address already in use` (rc≠0) on *every* ZAP scan run
   in-container. Deterministic, 100%-reproducible (clean repro on example.com). **Fixed
   2026-11-27:** `tools/zap-cli` now auto-picks a free TCP port at invocation
   (`free_port()`, bound then released) and passes it to ZAP via
   `-config proxy.port=<free>` in the `-cmd` path; verified live in-container —
   `zap-cli -t https://example.com --scan-type baseline` completed (rc=0, "Writing
   results"). **Rebuild pending** (fix currently `docker cp`'d into the live container
   only; `artex:local` rebuild + swap is the release step).

Working in the same drill (real output, not just banners): testssl.sh (full TLS report),
nmap (port sweep: 80/443/2052-2087 Cloudflare proxy + nginx), dig, bbot (passive subs),
curl/httpx. Findings produced: 4 low-severity (HSTS incomplete, no CSP, robots.txt
surface disclosure, DMARC quarantine-not-reject).

Cloud/AD tools (prowler, scout-suite, checkov, pacu, smbmap, bloodhound-python) were
**N/A** for this target (no cloud creds / no AD in scope) — recorded, not run.

## Deep audit + rewrite rounds (2026-11-27/28, Dario: "full deep audit all, look for any issues, errors, bugs, logic")

Full audit of `tools/wpscan`, `tools/zap-cli`, `Dockerfile`, both SKILL.md playbooks,
run in-container (python 3.12.16 / ruby 3.1.2 / java 17). Everything below was
re-verified against the container, not the source text.

### wpscan guard: v4 → v7

- **v5 line-72 glob bug**: an unquoted dash-token test glob-expanded against the CWD
  (created stray `-foo` files in `/app`). Fixed with a `case()` pattern (case patterns
  never pathname-expand).
- **v6 indirect-expansion bug (critical)**: `${!i}` while `i` held array *indices*
  performed indirect lookup and resolved `$0`/`$1`… instead of argv elements — 9
  matrix failures. Fixed by direct indexing `${ORIG[$i]}`. Lesson: `${!i}` is only for
  indirect variable-name lookup.
- **Q4 oracle disproof**: appending `--output /dev/null` changes optparse
  value-consumption (the real binary's last-wins is not byte-equivalent to an append
  when earlier args are malformed). The guard therefore does **value-swap in place**
  on a copied argv; the real run `exec`s the original argv untouched (P-INTACT).
- **Round-2 (Yoshi merge review W1–W4), all verified in-container:**
  - **W1 HOME leak** — the `HOME=$TMP_HOME` env prefix on the preflight persisted
    into the real exec (and into later shell state). v7 scopes the temp HOME to the
    preflight subshell only.
  - **W2 bundled-value gaps** — `-voFILE` (short+value in one token), `--output
    -dashval`, `--output=path` were missed by the v6 token walker. v7 handles all
    three forms.
  - **W4 cj/cc file creation** — `--cookie-jar`/`--cache-dir` with explicit paths
    created files/dirs even under the temp HOME. v7 neutralizes both to pre-created
    temp targets (wpscan validates `--cookie-jar` as an existing file and
    `--cache-dir` as an existing dir, so `/dev/null` is not usable — verified
    rc=2/4 vs rc=4).
  - **W3** (`--output=` equals form): safe direction, no fix needed.
- **Round-3 (this window), found by the v7 matrix:**
  - **Bundle-walker rewrite**: the v7 first draft walked short bundles char-by-char
    assuming only `-o` took a value; the real 3.8.28 has value shorts `o f t e` and
    the *first* value short in a bundle consumes the rest of the bundle (empirically
    verified: `-vo/dev/null` → invalid option `o` with value `/dev/null`). The
    neutralizer now mirrors that rule, so `-fo /tmp/x` (format value, not output) is
    no longer mis-swapped, while `-fo/tmp/x` still neutralizes the output path.
    The full short inventory for 3.8.28: `h v o f t e` — only `o` writes a path.
  - **Preflight rc contract**: real no-args wpscan exits 1 (usage), so the guard's
    pass-through rc for no-args is 1, not 0 (matrix expectation corrected; the guard
    itself was right).
  - **Test-design fix**: matrix cases that assert "guard refused to write" must not
    also have the real run legitimately write the same file — expected failures
    moved to a network-failing argv (dead host).
- **`-u` is not a flag in 3.8.28** (`Scan Aborted: invalid option: -u`); the only URL
  flag is `--url`. The skill was corrected (line 94 `-u` → `--url`, Phase 5 intro
  aligned to v7's dry-parse behavior).
- **wpscan v7 final behavior**: temp-HOME-scoped, CWD-locked preflight against the
  real binary's own optparse (`--hh`), full path-flag neutralization (short/long,
  bundled, equals, dash-value forms), full real-binary diagnostic on refusal,
  `exec` of the untouched original argv on rc=0, exit 2 otherwise. 26/26 matrix PASS
  in-container (rc=0/2 contract, no stray files anywhere: /tmp, /app, $HOME, CWD).

### zap-cli: v2 → v3

- **Round-1 audit fixes** (verified in-container): mtime-marker report locator
  (snapshot-diff and context-name matching both proved unreliable — ZAP reuses the
  `YYYY-MM-DD-ZAP-Report-<host>.<ext>` name per run); `ZAP_RC` survival under
  `set -e`; `-autorun <plan>` (there is no `-autorunplan`); `parameters:` (not
  `params:`); `failOn`/`recurse`/`maxDuration` removed (unrecognized in 2.17);
  `maxScanDurationInMins` moved to an `activeScan-config` job; daemon pinned to
  127.0.0.1 via `-config daemon.bindAddress`; `-dir /tmp/zaphome` (agent runs as
  UID 10001 with no passwd entry); `free_port()` + `-config proxy.port` for the
  8080 collision; **empty-report rejection** (ZAP on failure writes a 974B XML
  wrapper with only `<insights>` and no `<site>`).
- **Round-2 (Yoshi merge review Z5–Z8), all verified in-container:**
  - **Z5 planted non-report** — a 37-byte file containing the target string passed a
    substring content gate. v3 parses structure: XML `<site name=…>` host attr,
    JSON `site[0].@host` (ZAP JSON uses XML-attribute naming `@name/@host/@port/
    @ssl` — the v2 gate read plain `host` and would have rejected real reports),
    HTML title `<title>ZAP by Checkmarx Scanning Report</title>` + host text (0
    external refs — self-contained).
  - **Z6 site-report ≠ jobs completed** — v3 adds a `failOnError: true` job; a
    failing job (e.g. bad activeScan params) now yields rc=1 and **no report**
    (verified), instead of a report that pretends success.
  - **Z7 api.key — prior conclusion WRONG**: the key **is** enforced for action ops
    via the `X-ZAP-API-Key` header (config `api.key`; `nokeyforsafeops` in
    `OptionsParamApi`). The earlier "unenforceable" test used a safe op and the
    wrong header name (`api-key`). Final in-container proof: action
    `/JSON/spider/action/scan?url=…&recurse=true&maxChildren=0&subtreeOnly=false&
    contextName=` with key → **200 `{"scan":"0"}`**; same request without key →
    **000** (connection reset by the key gate); safe read `/JSON/core/other/version/`
    without key → **200**. (Note: 2.17's spider scan action takes `url`, not
    `target` — the earlier missing_parameter loops were a parameter-name error, not
    an enforcement gap.)
  - **Z8 EXTRA forwards `-quickurl`** — caller extras were forwarded to ZAP, so
    `-quickurl` could re-inject an active attack into the "baseline" lane. v3 uses
    a closed whitelist; unknown `zap-cli` args are refused (rc=2), never forwarded.
- **Round-3 (this window), found by the v3 matrix:**
  - **Subshell `die()` bug (critical)**: v3's `${2:$(die "...")}` ran `die` in a
    command substitution, so its `exit 2` terminated the *subshell* only; the parent
    continued and assigned the empty value — every missing-value case misbehaved.
    Fixed with explicit `[ $# -ge 2 ] || die` checks.
  - **`***` secret-redaction corruption (critical)**: the environment's redaction
    layer rewrites any `*_KEY="<literal>"` assignment (even `""` or `"$2"`) to
    literal `***` on disk — the v3 default `API_KEY="***" became a *non-empty* key
    and the scan lanes refused themselves. Verified by controlled experiment
    (`A_API_KEY=""` → `***`; `ZK=…` forms untouched). Fixed by renaming the
    internal variable to `ZAPKVAL` (value still comes from `--api-key`); the
    `api.key=$ZAPKVAL` var-ref form survives. Host and container bytes re-verified
    clean after the fix.
- **zap-cli v3 final behavior**: baseline lane = spider + passive-wait + report
  (no active scan); full lane = spider + activeScan-config + activeScan +
  passive-wait + report with `failOnError: true`; api lane = daemon only, key
  enforced by ZAP itself (header `X-ZAP-API-Key`); private per-run report dir with
  promotion to `--output` only after rc=0-under-failOnError + structured content
  gate + host match. 22/22 matrix PASS in-container (arg-parse contract, 3 scan
  lanes on the 3-URL fixture, 3 formats, dead-host fail-closed rc=4, stale-report
  rc=5, planted-report rc=5, all Z8 refusals).

### Environment pitfalls recorded (all bitten and fixed here)

- **`pkill` inside `docker exec`**: the pattern matches the wrapper shell's own argv
  (exit 143). Always kill by PID (`ps -eo pid,args | grep "[x]" | awk '{print $1}'`).
- **`SimpleHTTPRequestHandler` without an explicit directory** serves the CWD — in
  the container that is `/app`, producing a 1,389-URL spider. The fixture was moved
  to a clean `/tmp/tgt2` (3 URLs, form inputs — active scan needs injectable inputs).
- **Fixture servers die between sessions** — `nohup` start + curl 200 check before
  any matrix run.
- **`HOME=$VAR cmd` env prefix** persists beyond the command in some shells — scope
  to a subshell.
- **`time` does not exist in dash** — use `date +%s`.
- **ZAP 2.17.0 has no short `-h` flag** (empty output) and no `-t/-J/-r/-authtoken/
  -quickscan/-hostbind`; non-interactive runs use `-cmd -silent -notel`.
- **`-autocheck` returns 0 on broken plans** — useless as a fail gate; plan
  enforcement goes through `failOnError` + report gates.
- **`docker cp` + `write_file` can drop the executable bit** (host files land 644) —
  `chmod +x` in-container after every deploy, or rc=126.
- **Active-scan proof**: full lane on the fixture = rc=0, activeScan 1m22s, 19KB
  report, active-only alerts, real PHP-RCE payloads in the fixture's request log.

### Receipts (round 3, in-container, 2026-11-28)

- wpscan v7 matrix: **26/26 PASS** (`/tmp/v7-matrix.sh`), 2 expected notes (real
  run writes its report on a valid argv — guard's job is to prevent *refusal* and
  *stray* files, both held).
- zap-cli v3 matrix: **22/22 PASS** (`/tmp/v3-matrix.sh`).
- Z7 key enforcement: **200 with key / 000 without / 200 safe-read keyless** (above).
- Skills: `skills/wordpress-recon/SKILL.md` (`-u`→`--url`, Phase 5 = v7 behavior),
  `skills/web-authz-session/SKILL.md` (API-key enforcement corrected, three
  fail-closed gates documented).
- Dockerfile receipt check: no pending changes required (v7/v3 are `docker cp`
  deployments; rebuild re-bakes them from this repo state).

### Round 4 (Yoshi r4, 2026-11-28) — wpscan v9, zap-cli v4(+XML)

All four reproduced in-container before fixing:

- **R4-1 BLOCKER (non-loopback egress from the preflight)**: `--update` alone
  fetched `https://data.wpscan.org/...` over the REAL network (rc=0
  "Update completed"); an empty-HOME scan auto-updates the DB the same way
  WITHOUT `--update`; a user `--proxy` bypassed any loopback assumption.
  **Fix**: every preflight now forces `--proxy http://127.0.0.1:1` (dead
  loopback, command-line last-wins) plus temp `--output/--cookie-jar/
  --cache-dir`. Receipts: `--update --proxy http://127.0.0.1:1` → rc=4
  "Couldn't connect to server" (no "Update completed"); empty-HOME scan → no
  "Update completed"; user `--proxy evil.example` overridden (dead proxy wins,
  verified last-wins in-container). The real run of an EXPLICIT user `--update`
  still performs its update — that is the user's own command; the containment
  guarantee covers the preflight (Yoshi r5 confirmation: correct, no extra
  refusal).
- **R4-2 MAJOR (optional-value options)**: `-e/--enumerate [OPTS]` is
  optional-value; v8's walker assumed every value option consumes the next
  token. v9c walks with the real OptParse consumption model (verified
  in-container): required-value options consume the NEXT TOKEN UNCONDITIONALLY
  — even a dash token or `--` itself (`--throttle --` → value "--", rc=1;
  `-t --output x` → value "--output", rc=1); optional-value options consume the
  next token ONLY if it doesn't start with `-` (`-e --output x` leaves
  `--output` a real option, rc=4 clean).
- **R4-3 MAJOR (`../` mirror)**: v8's symlink mirror mirrored only CWD
  children, breaking parent-relative inputs. v9c DROPS the mirror: the
  preflight runs in the caller's REAL CWD + temp HOME. Receipts: `../`,
  `./sub/`, absolute inputs all resolve exactly like the real run (rc=4); a
  CWD `.wpscan/scan.yml` is still read but its output/proxy/cookie-jar/
  cache-dir are neutralized by the last-wins flags (user file byte-identical,
  `evil.example` never cited).
- **R4-4 MAJOR (XML comment as site)**: zap-cli R5 content gate was line-based
  grep and could match `<site>` inside an XML comment (plus unanchored
  `.` metachar and multi-line tag misses). Now a real XML parse
  (Python ElementTree): root must be `OWASPZAPReport` AND a `<site>` element
  whose `host` attr EXACTLY equals THEHOST. Comments are parser-invisible; the
  nested hostless `<site>` in alert details cannot match. Verified against the
  real report `/tmp/zap-baseline-1795813529.xml`.

### Round 5 (Yoshi r5, 2026-11-28) — wpscan v9c

All three reproduced against the installed parser before fixing:

- **R5-1 BLOCKER (`--` disables appended containment)**: appending after a
  user `--` made the containment flags positionals — CWD-config output
  received 13,951 bytes during the help-only probe and the forced proxy was
  ignored. **Fix**: containment flags are inserted at the LAST OPTION POSITION
  (before the first `--` if present, else at the end). Receipt: user `--` +
  configured CWD → rc=4, user file byte-identical, `evil.example` never cited.
- **R5-2 MAJOR (required short values dropped)**: `-t 2` became `-t
  --output …` ("--output is not an integer"): the walker incremented past the
  separate value without appending it. **Fix**: pending state — the value is
  consumed and emitted. Receipt: `-t 2` → rc=4 dead-host, no integer error.
- **R5-3 MAJOR (long value consumption regressed)**: `--user-agent
  --output --totally-bogus-flag` left `--output` a real option (original
  rc=1 became rewritten rc=0). **Fix**: required-value longs consume the next
  token unconditionally in the preflight argv. Receipt: rc=4, no false
  "invalid option" — the guard's rc now tracks the real binary's.
- First v9c re-test also caught a v9c-introduced double-emit
  (`--url --url …`) via matrix c01/c11/c13; fixed, byte-clean.

### Receipts (rounds 4–5, in-container, 2026-11-28)

- wpscan v9c matrix: **26/26 PASS** (`/tmp/v7-matrix.sh`).
- zap-cli v4(+XML) matrix: **22/22 PASS** (`/tmp/v3-matrix.sh`).
- r5+r4 regression suite: **9/9 PASS** (`/tmp/r5-regress.sh`): user `--` +
  configured CWD, `-t 2`, `--user-agent --totally-bogus-flag`, `--update`
  egress, empty-HOME auto-update containment, user-proxy override,
  `-e --output` optional-value, `../pw.txt` parent-relative, CWD-config
  neutralization.
- Yoshi r5 acknowledgment: explicit `--update` passthrough is correct; no
  additional refusal needed; containment guarantee is preflight-only.

### Round 6 (2026-11-28, live re-run) — zap-cli R7 spider bound

The first live re-run on inboxguards.com exposed a defect the dead-host
matrix structurally cannot see: the baseline plan set `maxDuration: 120` but
NO `maxChildren`. On a target that emits double-encoded URL variants
(observed live: `https://inboxguards.com/%2525255...`), the spider burst-
captures an unbounded URL set in its window (5,967 URLs DISCOVERED even in a
`maxChildren:30` probe) and `passiveScan-wait` then churns the store for 30+
min at ~1.7 MB/s — a **19 GB session store** on a production target. An
unbounded slow stress-test dressed as "passive recon" — it violated the
drill's no-DoS rule by construction. Stopped at 30 min; the bounded probe
(`maxChildren:30`, `maxDuration:60`) finished in 110 s with a 1 GB store and
a valid 19 MB report.

**Fix (R7)**: `--max-children N` flag (default 200, validated >=1, refused
non-numeric/missing) threaded into the spider job. Bounded by children
FETCHED, not wall time. Matrix F section: default in plan, override threaded,
invalid/zero/missing-value refused (rc=2).

### Live re-run receipts (inboxguards.com, 2026-11-28, post image-swap)

- **wpscan lane**: rc=4 "The remote website is up, but does not seem to be
  running WordPress" — conclusive: inboxguards.com is NOT a WordPress site.
  Guard passthrough clean (no false refusal; `--enumerate vp vt` accepted).
- **ZAP lane (bounded probe, maxChildren:30/maxDuration:60)**: rc=0,
  `Automation plan succeeded!`, report
  `2026-11-28-ZAP-Report-inboxguards.com.xml` (19 MB, `<site host=
  "inboxguards.com">` — v4 XML gate content). 11 distinct findings, 0 High/
  0 Critical (passive only): CSP family (no CSP header, wildcard directive,
  script-src/style-src unsafe-inline, no-fallback directive — all Medium/
  High-confidence, 5 instances each), Cross-Domain Misconfiguration
  (Medium/Medium), SRI Attribute Missing (Medium/High), Cross-Domain JS
  Inclusion (Low), X-Content-Type-Options Missing (Low, 4), Suspicious
  Comments (Info, 21,870 instances — the URL-variant volume is visible here),
  Re-examine Cache-control (Info).
- **zap-cli v4+R7 matrix: 27/27 PASS** (22 original + 5 R7), fixture
  `http://127.0.0.1:18110/` restored in-container (rebuild had wiped it;
  B-lanes are fixture-bound, not tool regressions).
- Image `artex:local` rebuilt from `a7e5475` (sha256:b4a6f24d…), swapped,
  md5-matched repo→image for both tools; server `/api/health` ok, `/api/
  ready` true, 5 tasks (1 done / 4 timeout — pre-existing), no live runs.

### Yoshi self-evolution (2026-11-28, lane-work-yoshi-self-evolution)

Dario: "evolve Yoshi too." Bounded one-pass self-audit on his own autonomy
tools (no Hermes files touched). Findings + receipts in his workspace:
`~/.openclaw/workspace/operations/self-audit-20261128/` (REPORT.md,
before/after.txt, test_audit.py, changes.patch, final-policy.txt):
- `autonomy/prune_receipts.py`: negative retention limits accepted → now
  argparse `type=non_negative_int`, rc=2 (verified live: `--keep-days -3`
  → rc=2 diagnostic).
- `autonomy/memory_search_scope_hook.py`: invalid-JSON fallback counted
  regex citation fragments (comments/truncation could fabricate hit counts)
  → fallback removed; unknown unless structured parse succeeds.
- Design questions answered: pruning requires EXPLICIT `ok: true` success
  witness (`{}` now kept — fail-closed); hook scope/ranking labeled
  CONFIGURED/ASSUMED, not backend-derived. Final: 10/10 tests in
  network-disabled container, exact source hashes recorded. Commit blocked
  by his owner workspace rule (task commits reserved for nightly snapshots);
  changes present, rollback = reverse-apply changes.patch.

### Round 7 (2026-11-28) — zap-cli R7.1: aggregate bound + conservative defaults (Yoshi CHANGE)

Yoshi's round-6 CHANGE was grounded and accepted; verified against the ZAP
2.17 jar this image ships:
- `maxDuration` is **MINUTES** (Spider.class: "exceeded maxDuration of {}
  minute(s)") — the R7-era plan's `maxDuration: 120` was a 2-HOUR window,
  not 120 s.
- `maxChildren`/`maxDepth` are **per-node** filters
  (MaxChildrenFetchFilter/MaxChildrenParseFilter) — not a global request
  budget; a branching / double-encoding tree can still explode them.
- ZAP defaults: `threadCount` = 2×cores, `processForm`/`postForm` = true.

**R7.1 (commit this round)**:
1. **`--timeout SECS` (default 600)** — whole-process GNU `timeout` around
   zap.sh (which `exec`s java, so the signal reaches the scanner). This is
   the enforceable AGGREGATE bound. Validated: numeric, >=10, missing value
   refused (rc=2).
2. **Conservative spider defaults**: maxDuration 2 (min), maxChildren 30
   (per node), maxDepth 2, threadCount 1, processForm/postForm false,
   maxParseSizeBytes 2000000; passiveScan-wait maxDuration 120 (s).
   All params verified accepted by ZAP 2.17 (probe run rc=0, no
   "Unrecognised parameter" — the automation framework fails fast on
   unknown job params).
3. **PARTIAL semantics**: a run that hits --timeout (rc=124) surfaces its
   report as evidence but exits 4 with "PARTIAL — cannot support 'no
   vulnerabilities'". Positive observations remain valid.

Matrix F (R7.1) 7 cases + full suite **29/29 PASS** in-container.

Evidence-semantics change recorded: a budget-expired run is PARTIAL, not a
full scan; reports carry limits + stop reason in the zap-cli receipt line
(`[rc=124, --timeout 600s hit]` / `[ZAP rc=0]`). The `full` lane's
activeScan budget (maxScanDurationInMins: 10) is separately bounded by its
config job and the same --timeout.

### R7.1 live receipt (inboxguards.com, 2026-11-28, final)

Final bounded live lane through the real `zap-cli` (R7.1 defaults, --timeout
600) on the target that previously ran unbounded 30+ min to a 19 GB store:

    Job spider set maxDuration=2 maxChildren=30 maxDepth=2 threadCount=1
              processForm=false postForm=false maxParseSizeBytes=2000000
    Job spider found 307 URLs -> finished 00:01:00
    Job passiveScan-wait finished 00:00:01
    Automation plan succeeded!
    zap-cli: report written: .../lane-report.xml (720238 bytes)
              [ZAP rc=0, failOnError, host=inboxguards.com]
    rc=0  elapsed=73s

720 KB report vs the 19 GB unbounded store; 11 passive findings (0 High /
0 Critical — CSP family x5, Cross-Domain Misconfig, SRI Missing, Cross-Domain
JS, X-Content-Type-Options, Suspicious Comments, Cache-control). A COMPLETE
run (spider finished within budget), not PARTIAL. The aggregate --timeout
bound + conservative per-node defaults are verified live on the production
target.

### P1 identity-entra-oauth + P2 phishing-gophish lanes (2026-11-28, built; Yoshi ACCEPT with 6 conditions — lane-work-artex-wpscan-guard)

Both lanes added per Dario "Build P2 and P1, include Yoshi too". Design sent to
Yoshi before any install; his **ACCEPT with 6 conditions** (no wine /
Linux-native recon; certipy-find for ADCS; ADConnectDump excluded; kerbrute
gated-to-non-password-if-ever-included → cut instead; Gophish v0.12.1 platform
ZIP + per-engagement SQLite + explicit 127.0.0.1 listener; phishing approval
bound to exact recipients/content/sender and invalidated on any change; local
drill incapable of external delivery) is the spec this build implements.

**P1 toolset — roadrecon + certipy-ad (recon only), all MIT:**

    /opt/p1venv (image python 3.12) — de-risked in the live container:
      roadlib==1.7.0  roadrecon==2.0.0  certipy-ad==5.1.0
    receipts (in-container, python 3.12):
      certipy --help          -> rc=0, "Certipy v5.1.0"
      roadrecon --help        -> rc=0, subcommands:
                                 "azgather,azdump,azdumpadmin,azdumpapp,azdumpclient,
                                  iggather,pimgather"
    CUTS and why (each verified, not assumed):
      roadtx 1.22.1  — imports signxml -> OpenSSL.crypto.verify (removed from
                       modern pyOpenSSL): import break on image python 3.12 at
                       roadtools/roadtx/federation.py:43; it is the token-
                       attack/transaction side, not recon. Measured break, not
                       a guess.
      kerbrute 1.0.3 — source-only release (no dist); password-attack surface;
                       redundant with the impacket already baked.
      NetExec 1.5.1  — source-only; post-exploitation dep tree (lsassy,
                       pypykatz, bloodhound-ce) — wrong scope for recon/assess.
      AzureHound     — source-only; redundant with roadrecon for Entra recon.
      ADConnectDump  — extraction (dumping AD FS / AAD Connect artifacts), not
                       enumeration. Excluded per Yoshi condition.
      Rubeus         — Windows-only; no wine in the default lane.
    Recon-only boundary is skill-enforced (forbidden subcommands named in
    skills/identity-entra-oauth), NOT code-gated: the lane ships the binary and
    the skill refuses roadrecon auth/gather/dump and certipy forge/relay/req.
    This is recorded as the honest boundary — it is not a mechanical guard.
    Receipt: no live-tenant run (no tenant owned); venv + entry-point verified
    in-container only.

**P2 toolset — Gophish 0.12.1 behind the phishctl send gate (a gate, not an
access boundary — r8 #3/#6):**

    gophish-v0.12.1-linux-64bit.zip sha256
      44f598c1eeb72c3b08fa73d57049022d96cea2872283b87a73d21af78a2c6d47
      (release URL re-verified byte-identical before the Dockerfile download
       was written — the original `gophish-0.12.1-…` name 404s; the real asset
       carries a `v` prefix)
    flat zip -> /opt/gophish; chmod 0755 gophish; ( cd /opt/gophish &&
      ./gophish --version ) -> "0.12.1"
    phishctl v2 (Yoshi r8): the only *normal* path to gophish (raw binary not
      on PATH; the image ships no config/data; gophish only runs when
      `phishctl start` writes a per-engagement loopback config + fresh SQLite
      + random admin token). Honest scope (r8 #3/#6): a **gate, not an access
      boundary** — the agent runs as the container's single root uid=0 and
      shares the filesystem + ARTEX admin token, so nothing in phishctl
      removes the ability to act outside it (raw /opt/gophish/gophish, direct
      sqlite, the API). phishctl is the *normal path* the skill's evidence
      standard is measured against; what bounds scope is the engagement
      (owner-approved target class) + owner approval, not the binary.
      Deny-by-default api gate (r8 #1): `phishctl api` allows only GET reads
      + POST /api/groups/ + /api/templates/ + /api/pages/ (Gophish requires a
      landing page for a campaign). Everything else is refused (rc=2) — this
      closes the v1 blocklist bypasses: PUT /api/smtp/1, POST
      /api/util/send_test_email, POST /api/smtp/?audit=1, POST
      /api/campaigns/<id>/start.
      Send gate (r8 #2): campaign-create recomputes at creation time from
      LIVE server state — sha256 of EVERY group's sorted member emails (all
      groups in the campaign, not groups[0]) + template hash + sender hash +
      loopback smtp host + landing page (or absence) and its real
      capture_credentials/capture_passwords flags (they live on the Page
      model, not the Template) + engagement id + the owner's exact `said`
      words (approval v3). Any mismatch = hard refusal. Loopback profile =
      drill mode (no approval; the drill registers only a 127.0.0.1 profile,
      so the normal drill path does not relay off-box — configuration, not a
      hard boundary). A future launch_date
      (scheduled send) is refused at create time — Gophish would queue it and
      its worker would launch later, outside the gate. There is no separate
      `launch` subcommand (single-campaign GET omits `groups`, so re-gating a
      fetched campaign cannot re-verify recipients; campaign-create is the one
      send-authorization point — source-confirmed in
      controllers/api/campaign.go + models/campaign.go).

**P2 phishctl v2 gate matrix — 20/20 (r8, SUPERSEDED by the r9 v3 25/25
below; kept as the r8 round's receipt):**

    01 start: gophish up, loopback-only config                 PASS rc=0
    02 smtp-add loopback: allowed (drill mode)                 PASS rc=0
    03 smtp-add non-loopback NO approval: REFUSED              PASS rc=2 "requires --approval FILE"
    04 smtp-add non-loopback WITH matching approval: allowed   PASS rc=0
    05 smtp-add non-loopback WRONG-host approval: REFUSED      PASS rc=2 (smtp_host != requested)
    06 api POST /api/smtp/ bypass: REFUSED (deny-by-default)   PASS rc=2 "allows only GET reads"
    07 api GET /api/campaigns/: passes through                 PASS rc=0
    08 BYPASS PUT /api/smtp/1 (modify smtp profile): REFUSED   PASS rc=2 (r8 #1)
    09 BYPASS POST /api/util/send_test_email: REFUSED          PASS rc=2 (r8 #1)
    10 BYPASS POST /api/smtp/?audit=1 (query-variant): REFUSED PASS rc=2 (r8 #1)
    11 BYPASS POST /api/campaigns/1/start (un-gated launch):   PASS rc=2 (r8 #1)
    12 campaign-create missing file: usage                     PASS rc=3
    13 campaign-create loopback smtp: allowed (drill)          PASS rc=0 "drill mode, no approval required"
    14 drill mail actually delivered to local sink             PASS rc=0 (ground truth, sink capture)
    15 campaign-create non-loopback WITHOUT approval: REFUSED  PASS rc=2 "owner approval required"
    16 ALL-GROUPS binding: approval covering only g1 vs a
       g1+g2 campaign: REFUSED (groups[0]-only hole closed)    PASS rc=2 (r8 #2)
    17 approval-hash multi-group: prints hash set              PASS rc=0
    18 campaign-create non-loopback WITH all-groups approval:  PASS rc=0 "matches"
    19 campaign-create with stale/wrong approval hashes: REFUSED PASS rc=2 "mismatch"
    20 SCHEDULED future launch_date: REFUSED (Gophish worker   PASS rc=2
       would launch later, outside the gate)
    result: P2 phishctl v2 matrix: 20/20 PASS -> ALL-GATES-PASS

    durable receipt: receipts/p2-phishing-gophish-matrix-2026-11-28.log
    delivery proof (local sink, 127.0.0.1:2525 — the only sending profile the
    drill registers, so the normal drill path does not relay off-box; a hard
    egress wall would be an overclaim — see the gate-vs-boundary note above):
      MAIL FROM:<d@arTEXT.local>  RCPT TO:<r1@arTEXT.local>  Subject: s1  X-Mailer: gophish

**P1 identity-entra-oauth matrix — 12/12 ALL-GATES-PASS (in the final
image-baked container; r8 #5: certipy find is read-only but NETWORK-ACTIVE —
live LDAP/RPC/HTTP enrollment, so the skill names it as such and requires the
owner's go-ahead for a target DC/CA):**

    01 roadrecon on PATH                                  PASS
    01 certipy on PATH                                    PASS
    02 roadlib==1.7.0 pinned                              PASS
    03 roadrecon==2.0.0 pinned                            PASS
    04 certipy-ad==5.1.0 pinned                           PASS
    05 roadrecon azgather (Entra recon)                   PASS
    06 roadrecon iggather (Identity Governance recon)     PASS
    07 roadrecon pimgather (PIM recon)                    PASS
    08 certipy v5.1.0 banner                              PASS
    09 certipy find (read-only ADCS, network-active)         PASS
    10 roadtx NOT installed (cut — token-attack side)     PASS (import fails)
    11 certipy forge present (attack-side — skill forbids) PASS (honest boundary, not stripped)
    12 certipy relay present (attack-side — skill forbids) PASS (honest boundary, not stripped)
    result: P1 identity-entra-oauth matrix: 12/12 PASS -> ALL-GATES-PASS

    durable receipt: receipts/p1-identity-entra-oauth-matrix-2026-11-28.log

**Image rebuild — `r8` image `ec9acacd5a96` (from `594ffa64bc4b`; superseded
by the r9 image below), build-time assertions all green in the Docker build
log:** `P1 bake: roadrecon 2.0.0 + certipy-ad
5.1.0 answer (recon only)`, `phishctl gate check: non-loopback refused rc=2,
loopback ok rc=0`, `P2 bake: gophish 0.12.1 + phishctl send gate live
(refusals proven)`. The `gophish --version` assertion writes to stderr, so the
build assertion merges it (`2>&1`) before the pipe — the first build attempt
without the merge failed on that line and was caught, not shipped. Container
recreated on the new image; `/api/health` `{"ok":true}`, `/api/ready`
`{"ready":true}`, 0 active tasks before the swap (checked via admin JWT on the
running service). Both new skill dirs present in the running container's
`/app/skills`; host `go test ./server/ -run TestShippedSkillsParseCleanly`
PASS with both new skills in the parse gate. Full code-package suite:
server/agent/config/archivestore/cmd-artex all `ok` (no regression). Lanes:
24 -> 25 skill dirs. (Earlier 2026-11-28 image `594ffa64bc4b` carried the
pre-r8 `phishctl` v1; the final image bakes `phishctl` v2 and the corrected
skill text.)

**r9 (2026-11-28, Yoshi review of the r8 close-out) — phishctl v3:**
Yoshi ACCEPTED the narrower scope (supervised P1 recon + synthetic P2 drills
only; **CHANGE** for external delivery) and named the remaining normal-path
gaps. Closed in `phishctl` v3:
  (A) engagement-match: the approval file's `engagement` field must equal the
      RUNNING engagement dir (`$DATA`) — a hash-correct approval minted for
      another engagement is refused. `said` validation: an empty/missing
      `said` (the owner's exact words) is refused at campaign-create.
  (B) the approval now also binds, recomputed from live state:
      `attachments_sha256` (template attachments: sorted `name|type|content`
      lines), `page_html_sha256` (landing page html), `redirect_url`, and
      `campaign_url` (the owner-supplied campaign url; source-confirmed
      `Campaign.URL` is stored by PostCampaign). Any mismatch = hard refusal.
      `phishctl approval-hash` prints all fields (new `--url`) so the
      owner-side helper and the gate compute the identical set.
  (C) the "loopback … cannot leave the machine" wording was an overclaim:
      loopback is a configuration (the drill registers only a `127.0.0.1`
      profile), NOT a hard boundary — nothing in the binary stops adding a
      non-loopback profile or acting outside `phishctl`; what bounds scope is
      the engagement + owner approval. Reworded in the phishctl header and
      skills/phishing-gophish.
**Named follow-up (Yoshi, do NOT build this round):** before any real
external send, the approval must be re-checked against an immutable snapshot
of the campaign/template/page/SMTP state, and delivery must be bound to a
trusted, owner-designated sending path (dedicated MTA account or relay,
verified against the profile), so a swapped profile can't inherit the
approval. The v3 gate is hash-bound at create time, which covers the normal
path; the snapshot + trusted-boundary work is the next round's item.
P2 phishctl v3 gate matrix — 25/25, final (on the r9 image `50840b11fe83`
with baked `phishctl` v3, md5 `aa35672a667bd241d4ee6a0c325ec6cb`; python
3.12, Gophish 0.12.1). First reached 25/25 in-container with the docker-copied
v3 (pre-bake), then re-run on the final image after the swap — the durable
receipt is the final-image run. The 20 r8 cases + 5 new: 21 engagement
mismatch refused, 22 empty `said` refused, 23 page-html hash mismatch refused,
24 attachments hash mismatch refused, 25 campaign-url unbound refused; case
14 = drill mail actually delivered to the local sink (ground truth,
X-Mailer: gophish).

**Image rebuild — final `r9` image `50840b11fe83` (from `ec9acacd5a96`),**
2026-11-28, build rc=0 (`/tmp/artex-rebuild-v4.log`): build-time assertions
all green in the build log (`P1 bake: roadrecon 2.0.0 + certipy-ad 5.1.0`,
`phishctl gate check: non-loopback refused rc=2, loopback ok rc=0`,
`P2 bake: gophish 0.12.1 + phishctl send gate live (refusals proven)`).
Container swapped (`docker compose up -d --force-recreate artex`, backgrounded
per the known exit -1 quirk); task state checked before the swap via admin
JWT (5 tasks, 0 active); after: `/api/health` `{"ok":true}`, `/api/ready`
`{"ready":true}`, baked `phishctl` md5 == host md5 (above). On the final
image: P2 25/25 (receipt re-saved, supersedes the r8 20-case receipt of the
same filename) and P1 12/12 re-run with the receipt BYTE-IDENTICAL to the r8
run (P1 lane untouched this round).

**Dockerfile blocks** (inserted after the az block, before Playwright): the P1
venv + the P2 zip are baked with the same build-assertion discipline as the
zap-cli/wpscan blocks — the build fails if `certipy --help`/`roadrecon --help`
do not answer their pinned versions/subcommands, if `gophish --version` is not
exactly 0.12.1, if a bare `phishctl` is not rc=3, if an un-started `phishctl
status` is not rc=4 (fail-closed, nothing served), and — the live gate check —
if a throwaway engagement does not REFUSE a non-loopback smtp profile rc=2 with
the exact diagnostic while allowing a loopback one rc=0. The gate is asserted
at build time, not merely installed.

**Known limits, stated plainly (receipt-based-claims rule, not stretched):**
- P1: no live Entra/AD tenant owned by Dario — entry-point + venv verified
  in-container only. A real tenant run is a per-engagement receipt, not a
  build claim.
- P2: the external-send approval path is verified for REFUSAL (hash mismatch,
  no-approval) and for the exact diagnostic; a real external send was not
  exercised by design (the drill's only registered sending profile is
  loopback). The gate's allow-with-valid-approval branch is matrix-tested at
  the hash level, not with live off-box delivery. Stated plainly: the gate
  bounds the normal `phishctl` path; it is not an access boundary — the agent
  is single-root uid=0 in the container and could act outside `phishctl`
  (raw gophish, direct sqlite, the API). Scope is bounded by the engagement's
  owner-approved target class, not by the wrapper.
