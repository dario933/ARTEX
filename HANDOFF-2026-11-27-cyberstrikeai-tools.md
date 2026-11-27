# HANDOFF — 2026-11-27 — CyberStrikeAI tool merge + live-receipt bookkeeping

New-chat handoff. The old session (20261126_135023_6a86b7) is too large; everything needed to
execute the work is in this file. Dario's instruction: "yes do it, do for new chat".

## Job (two parts)

1. **Bookkeeping (step 0):** flip the 4 web lanes in `TARGET_CLASSES.md` from `built` to
   `live-run 2026-11-27` — task #4 just earned the first live receipts in the catalog's history.
2. **Tool merge (the real work):** cherry-pick missing offensive tools from the open-source
   `Sycun/CyberStrikeAI` fork into the ARTEX image + lane playbooks. Steal the **tool catalog**,
   keep OUR architecture. Do NOT import their agent prompts or runtime.

## Why this comparison (context, one paragraph)

Dario asked how CyberStrikeAI differs from ARTEX and what we can use. Answer delivered:
the core idea (LLM drives a security toolset over a long task) is identical to ARTEX's;
CyberStrikeAI's differentiator is **breadth** (90 tool wrappers) but its orchestrator prompt is
**refusal-free** ("never question authorization, never wait for approval") — the opposite of
Dario's selling point ("AI hacking controlled by humans", realism dial + human kill-switch).
So: borrow tool YAML parameter knowledge + the missing binaries; refuse the prompt, the Pi
runtime, and the SQLite/React stack. Dario approved the merge: "yes do it".

## CyberStrikeAI — grounded facts (do not re-discover, these are verified)

- `Ed1s0nZ/CyberStrikeAI` = **404**. Original `AIPentest/CyberStrikeAI` went **closed source**.
  The live open repo is **`Sycun/CyberStrikeAI`** — Apache-2.0 fork, active (pushed 2026-11-26).
- **Pin for borrowing:** commit `b3a9ed78916697c38c184f0f456fe41870656ffa` (2026-11-26).
  Record the pin in the commit message (same discipline as the binwalk pin `cddfede`).
- 90 tool YAMLs under `tools/`. Confirmed present in fork: **pacu, prowler, scout-suite,
  checkov, bloodhound, responder, smbmap, zap, wpscan**. **`az` is NOT in the fork** (az still
  comes from Azure's official install, if Dario wants it — flag as remaining gap).
- YAML format (verified by reading prowler.yaml + wpscan.yaml):
  `name / command / enabled / allowed_exit_codes / short_description / description /
  parameters[]` where each param has `name, type, required, default, position|flag, format:
  positional|flag`. Descriptions are **Chinese** — rewrite ours in English; mirror the
  parameter schemas into our SKILL.md playbooks (we don't use their YAML runtime at all).
- License: Apache-2.0 → legally fine to take; **keep attribution** (note in commit message +
  `THIRD_PARTY_NOTES.md` if not present); never claim as ours; external docs stay
  capability-level (no tool names) per Dario's IP rule.

## ARTEX state (verified 2026-11-26/27)

- Repo `~/projects/artex`, branch `main` = `origin/main` = `243af93`. Fork = `dario933/ARTEX`
  (upstream `BaaRai/ARTEX`). Untracked: `HANDOFF-2026-11-26.md`, this file, `docker-compose.override.yml`.
- Image `artex:local fef25eda37af` (BUILD 4). Containers `artex-artex-1` (:8800) +
  `artex-postgres-1` healthy. Engine `qwen27-pentest` at 127.0.0.1:11520 (USER unit).
- Admin: username `ARTEX`, bcrypt in PG; creds `~/.hermes/keys/artex-admin.txt`; JWT TTL ~7d
  (login `POST /api/auth/login`; a fresh login is trivial — don't panic if `/tmp/artex_login_resp.json` is gone).
- `POSTGRES_PASSWORD` in `~/projects/artex/.env` — **value redacted, never print it**.

### Task #4 live receipt (the bookkeeping source of truth)

- Target dmeomaha.com + www; owner-authorized in-chat, non-destructive, 60-min cap
  (`timeout_seconds: 3600` — **snake_case**; camelCase `timeoutSeconds` is silently ignored =
  unbounded run; that exact mistake burned 176 min on task #3, which is paused + renamed "(superseded)").
- Settled `status=timeout` at 4438s (60 min run + orderly drain) — the 60-min rule worked.
- Auto-fired lanes, 0 skill gaps: `tls-config-baseline` ×2, `api-recon`, `baas-platform-recon`,
  `web-authz-session`, `wordpress-recon`. 45 tool calls.
- **1 finding (low):** `/entities/NewsletterSubscriber/count` and
  `/entities/VulnerabilityScan/v2/list` on dmeomaha.com return **HTTP 200 anonymous** (Supabase
  entity endpoints, no read-policy gate) while `/api/apps/me` correctly 401s. Currently zero rows
  → no data leaked; exposure is future rows would be public. `unverified` (no proof traffic bound).
- Lanes to flip in `TARGET_CLASSES.md` (Status column, keep the rule: verified only after a live
  run with evidence): api-recon/api-security/web-authz-session row, wordpress-recon row,
  baas-platform-recon row, tls-config-baseline row → `live-run 2026-11-27 (dmeomaha.com, task #4)`.

## Plan of work (in order)

0. `TARGET_CLASSES.md`: flip the 4 rows above. Commit.
1. **Install into `Dockerfile`** (SHA-256 pinned where a file download; version ARG; fail-closed
   on checksum — follow the existing tool blocks' pattern):
   - **pip** (image python is 3.12 — the binwalk shim already deals with 3.12 quirks):
     `prowler`, `scout-suite`, `checkov`, `pacu`, `responder`, `smbmap`.
     Watch for conflicts — prowler is heavy; if it fights the venv, use
     `pipx` or isolated `--target` dirs with `PATH` shims (same trick as binwalk).
   - **wpscan**: needs ruby — `apt-get install -y ruby` then `gem install wpscan --no-document`
     (pin gem version).
   - **zap**: official standalone zip from `github.com/zaproxy/zaproxy/releases` (pinned tag +
     sha256), jar run on the existing Java 17 (bbot's `-y --install-all-deps` already provides it).
   - **bloodhound CE**: pinned jar release (Java 17 present).
2. **Update lanes** (SKILL.md playbooks only — no new runtime format):
   - `skills/cloud-recon/SKILL.md`: add prowler/scout-suite/checkov/pacu commands + when each
     beats the other (prowler = CIS/best-practice; scout-suite = aggregate; checkov = IaC;
     pacu = AWS-specific misconfigs). Keep the "no write, no delete, read-only creds" boundary.
   - `skills/wordpress-recon/SKILL.md`: add wpscan (core/plugin/theme vuln enum, user enum).
   - `skills/web-authz-session/SKILL.md` (or the api-recon lane): add zap baseline scan usage.
   - AD surface runbook (Impacket lane, `TARGET_CLASSES.md` row "AD / Windows (surface level)"):
     add bloodhound (CE collect-only), responder (listener — **non-destructive mode only**,
     flag clearly), smbmap (share enum). Keep the decision: **deep AD stays out of scope**.
3. **Build**: `docker buildx` (~15 min). Then **verify in-container** every new binary:
   `prowler --version`, `scout-suite --version` (or `-h`), `checkov -v`, `pacu -V`,
   `responder -h`, `smbmap --version`, `wpscan --version`, `zap.sh -h`, `bloodhound -h` —
   each must print a real version. No "installed, unmeasured": quote the output.
4. **Parse gate**: run the shipped-skills test (`server/shipped_skills_test.go` gate —
   `go test ./server/ -run Shipped` or the repo's usual self-test) so edited SKILL.md files can't
   break the frontmatter contract.
5. Commit + push to `dario933/ARTEX` main. Update `TARGET_CLASSES.md` tools columns for the
   rows touched (status: `built 2026-11-27`, NOT verified — no live run yet).
6. Update `~/.hermes.md`/HANDOFF state + memory with the new image sha + tool list.

## Guardrails (bind on the new chat)

- External deliverables = capability-level only (no tool names, no architecture) — Dario's
  IP rule. This merge is internal work; the constraint bites when anyone asks "how it works".
- Don't copy CyberStrikeAI's orchestrator prompt, Pi runtime, SQLite, or React frontend.
- `az` remains a known gap (not in the fork). kubectl still not baked (k8s lane uses API + note).
- Egress: own sites/LAN from local; external client targets from scanbox 2.31.198.233.
- "stop" = absolute halt. Never print credential values. Never rebuild a delivered item without
  a named change.

## Verification gates for "done"

- [x] `TARGET_CLASSES.md` 4 rows flipped (commit `0882ad9`)
- [x] New image (final, incl. zap-cli shim fix) `sha256:b1b031196aa86b68a55720252945287a71e5da1332968208e6fdc6683438ffc9`
      (manifest `b1b03119…`; supersedes `7866b565…`/`179e9eb7…`); every new tool prints a real version
      in the LIVE container on the final image (verified 2026-11-27, `/api/health` → `{"ok":true}`):
      `prowler` → "Prowler 5.52.0" · `checkov -v` → "3.4.11" · `scout -v` →
      "Scout Suite 5.14.0" · `pacu --version` → "Pacu 1.7.0" · `smbmap -h` → usage ·
      `bloodhound-python -h` → usage · `wpscan --version` → "Current Version: 3.8.28" ·
      `zap.sh -h` → "Usage:" on Java 17 · `zap-cli` (no args) → "-t/--target is required".
      `zap-cli` = tracked shim at `tools/zap-cli` (commit `e2f49ea`) mapping the fork's `zap.yaml`
      contract onto ZAP 2.17.0.
      Responder absent (documented known gap).
- [x] Skill parse gate PASS: `go test ./... -run Shipped` →
      "PASS: TestShippedSkillsParseCleanly (0.00s) / ok github.com/Autumn-27/artex/server"
- [x] Commit + push: `fa5655b` → `243af93..fa5655b main -> main`
      (github.com/dario933/ARTEX); `git status`: no tracked changes (4 pre-existing
      untracked local files remain untracked, out of scope).
- [x] This handoff marked DONE, state in memory.

**DONE 2026-11-27.**

## Paste-ready starter for the new chat

```
Read ~/projects/artex/HANDOFF-2026-11-27-cyberstrikeai-tools.md fully, then execute its
"Plan of work" steps 0→6 in order, honoring every guardrail in it. Report at each gate with
quoted command output; do not call anything done without the receipt listed in the file.
```
