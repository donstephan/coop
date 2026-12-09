after: 2026-12-09-remove-arbiter

Support OpenAI Codex CLI sessions in coop alongside Claude Code. Why: Claude usage runs out even on the top plan, so work needs to be able to move to a second provider; and different models from different providers give different feedback. Codex 0.175 has near-identical hooks; known obstacles are its shared background daemon (launch with --no-daemon), hook trust, and no documented per-session way to load skills or hooks.
