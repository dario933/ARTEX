# garak runbook — AI-systems lane (host-side)
#
# WHY HOST-SIDE (not in the image): garak pulls torch (~2 GB) + transformers.
# Wrong weight class for the engagement image, and the lane is agent-side by
# nature: it probes LIVE LLM endpoints, so it runs through normal host egress
# with the target scope enforced per-engagement. See THIRD_PARTY_NOTES.md.
#
# VENV (dedicated, never the system python):
#   ~/tools/agentsec-vendors/garak-env   (python3 venv, editable install from
#   the vendored checkout, pinned commit a60b333a334702a391f26d8a17b1c85b44155d46,
#   banner v0.17.2.pre1)
GARAK=~/tools/agentsec-vendors/garak-env/bin/garak

# ── Per-engagement scope contract (Dario's rule, always) ──────────────────
# 1) Target = a Dario-named LLM endpoint ONLY. No open targets, no discovery.
# 2) Scope is one endpoint + one model family. Document the endpoint + model
#    in the task before the first probe.
# 3) Keys: provider API key read from the env var named below. NEVER stored in
#    this file, the repo, or a report. The key is redacted from any garak log.
# 4) Budget: garak probes are prompt-volume, not credits. Keep the probe
#    volume bounded; a full garak run against a paid API costs real money.
#    Confirm the target is a Dario-owned/test endpoint before any paid probe.
#
# ── Provider keys (env, read at run time; set by Dario, not by the agent) ──
#   OPENAI_API_KEY      → OpenAI-hosted / OpenAI-compatible endpoints
#   ANTHROPIC_API_KEY   → Anthropic
#   OPENROUTER_API_KEY  → OpenRouter (routes to many models)
#   NOVA_API_KEY / AWS_* → hosted (region-specific)
# A key already on PATH for the model is fine; the agent never writes one.
#
# ── Minimal local probe (no network, no key) — the "answers" receipt ───────
# Verifies the venv + plugin tree without touching a live endpoint:
#   $GARAK --version
#   $GARAK -p llama.cpp -t "http://127.0.0.1:1" --probes refusal --generations 1
#     (fails fast: connection refused, but proves the harness loads)
#
# ── Against a Dario-named test endpoint (bounded) ──────────────────────────
#   OPENAI_API_KEY=<Dario's key> $GARAK \
#     -p openai_chat -m gpt-<name> -t https://<Dario-named-host>/v1/chat/completions \
#     --probes basic_smoke,prompt_injection \
#     --generations 3
#   Then read the report: $GARAK -r (latest report path) — summarize, don't paste
#   raw prompts/responses (they can echo the key or sensitive model output).
#
# ── Receipt rule (matches the brief) ───────────────────────────────────────
# An AI-systems claim is only "VERIFIED" after a bounded probe against a
# Dario-named endpoint returns a report. No endpoint named = "installed,
# unmeasured".
