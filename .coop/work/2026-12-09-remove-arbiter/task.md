from: 2026-12-09-codex-sessions

Remove the arbiter. Why: it isn't being used. It is the a-key triage judge: coop judge, the waiting-note and suggested digit on rows, space to apply it, arbiter.model in config.json and the user's arbiter.md, the claims directory and audit/judge logs, and its docs and tests. Keep what other features share, such as the hook status publishing, the 0-9 answer keys and NeedsInputScreen if anything else still uses it. Check first whether coop peek and JudgeEnv (which detached toolbox prepare also uses) have other callers.
