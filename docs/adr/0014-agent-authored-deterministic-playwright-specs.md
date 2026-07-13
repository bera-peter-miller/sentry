# Session authoring produces deterministic Playwright specs, not an exploratory browser agent

[[Session synthesis]] is "agentic" in that an agent authors and parametrizes a session's script, not in that an agent autonomously decides what to click on a live page at run time. The agent reuses a target's existing page objects, helpers, and fixtures (where available) rather than re-discovering the DOM every run. This gives reliable pass/fail, precise [[finding]] attribution, and is far cheaper to run at scale (many personas × many sessions) than an LLM driving a browser step by step.

## Rejected

- Freeform computer-use-style exploration of the live UI — harder to make "what got hit" precise, non-deterministic pass/fail, much more expensive per run.
