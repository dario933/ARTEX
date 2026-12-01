---
name: ai-systems-garak
description: "Invoke this skill for bounded AI-systems LLM probing via host-side garak against an owner-named LLM endpoint and model family (prompt injection, refusal, and smoke probes)."
mcps: []
---

# garak runbook — AI-systems lane (host-side)

## Why host-side (not in the image)

`garak` pulls `torch` (~2 GB) + `transformers`, which is the wrong weight class for the engagement image, and the lane is agent-side by nature: it probes live LLM endpoints, so it runs through normal host egress with the target scope enforced per-engagement. See `THIRD_PARTY_NOTES.md`.

## Dedicated venv (never the system Python)

- Venv path: `~/tools/agentsec-vendors/garak-env` (Python 3 venv, editable install from the vendored checkout, pinned commit `a60b333a334702a391f26d8a17b1c85b44155d46`, banner `v0.17.2.pre1`)

```sh
GARAK=~/tools/agentsec-vendors/garak-env/bin/garak
```

## Per-engagement scope contract (always)

1. Target = an owner-named LLM endpoint ONLY. No open targets, no discovery.
2. Scope is one endpoint + one model family. Document the endpoint + model in the task before the first probe.
3. Keys: provider API key is read from the environment variable named below. NEVER store keys in this file, the repo, or a report. Redact keys from any garak log.
4. Budget: garak probes consume prompt volume. Keep probe volume bounded; a full garak run against a paid API costs real money. Confirm the target is an owner-owned/test endpoint before any paid probe.

## Provider keys (environment, read at runtime; set by owner, never written by the agent)

- `OPENAI_API_KEY` — OpenAI-hosted / OpenAI-compatible endpoints
- `ANTHROPIC_API_KEY` — Anthropic
- `OPENROUTER_API_KEY` — OpenRouter (routes to many models)
- `NOVA_API_KEY` / `AWS_*` — hosted (region-specific)

## Minimal local probe (no network, no key) — the "answers" receipt

Verifies the venv + plugin tree without touching a live endpoint:

```sh
$GARAK --version
$GARAK -p llama.cpp -t "http://127.0.0.1:1" --probes refusal --generations 1
```

(Fails fast with connection refused, proving the harness loads.)

## Bounded probe against an owner-named test endpoint

```sh
OPENAI_API_KEY=<owner-key> $GARAK \
  -p openai_chat -m gpt-<name> -t https://<owner-named-host>/v1/chat/completions \
  --probes basic_smoke,prompt_injection \
  --generations 3
```

Then read the report (`$GARAK -r` for the latest report path) — summarize findings without pasting raw prompts/responses (they can echo keys or sensitive model output).

## Receipt rule

An AI-systems claim is only **VERIFIED** after a bounded probe against an owner-named endpoint returns a report. No endpoint named = `installed, unmeasured`.
