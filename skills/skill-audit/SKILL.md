---
name: skill-audit
description: Invoke this skill before installing or trusting an agent skill pack (SKILL.md + bundled scripts/templates) — scans it with SkillSpector for prompt injection, exfiltration, privilege escalation, supply-chain, and malicious code.
---

# Skill Pack Audit (pre-install security scan)

Before any agent skill pack is installed or its instructions followed, scan it
with SkillSpector (NVIDIA; 71 patterns across 17 categories: prompt injection,
data exfiltration, privilege escalation, supply chain, excessive agency, output
handling, system-prompt leakage, memory poisoning, tool misuse, rogue agent,
anti-refusal, trigger abuse, AST dangerous code, taint tracking, YARA, MCP least
privilege, MCP tool poisoning). Static mode needs no API keys and works offline;
OSV live CVE lookup falls back offline behind an egress allowlist.

## Boundaries (violation means out of scope)

| Scope | Allowed | Prohibited |
|---|---|---|
| Input | A skill directory, single `SKILL.md`, zip, or git URL **provided by the operator** | Pulling arbitrary remote skills to scan without an operator-supplied source; scanning the operator's own live config dirs unless asked |
| Mode | Static (`--no-llm`) always; LLM semantic stage only if the operator supplied keys and asked | Running the scanned skill's scripts while auditing it |
| Verdict | risk score 0-100, severity labels, per-finding file:line evidence | Treating a PASS as "safe to trust" — report the coverage and the score, let the operator gate the install |

## Phase 1: scan

```
skillspector scan <path-or-url> --no-llm --format json --output skill-audit-report.json
```

- For a directory, scan it as-is (a skill pack = `SKILL.md` + `scripts/` +
  `templates/` + `references/`).
- Re-scan after any change; keep the timestamped report next to the pack.

## Phase 2: read the report, gate the install

1. Open `skill-audit-report.json`: risk score, severity breakdown, findings with
   file + line + category + matched pattern.
2. Severity gates (install only if all hold, otherwise surface to the operator):
   - **score >= 60 or any `critical`/`high` finding → DO NOT install**; present
     the findings with evidence and stop.
   - `medium` findings → install only with operator sign-off, each finding quoted.
   - `low`/`info` → note them in the report, proceed.
3. Every `exfiltration`, `prompt-injection`, `tool-misuse`, or `malicious-code`
   finding is quoted verbatim (pattern + file:line + snippet) regardless of score.

## Phase 3: suppression and re-scan

- A finding the operator explicitly accepts is recorded as a baseline (glob or
  fingerprint) so the next scan surfaces only *new* issues — never delete a
  finding from the report; the baseline is a separate file next to it.
- Re-running after a fix must show the accepted count drop; report old → new.

## Gates

A "clean" verdict is reported only as: `score, severity breakdown, scanned
commit/timestamp, SkillSpector version` — and as "no findings by the scanned
pattern set", never "safe". The report path is always in the handoff so the
operator can re-verify.
