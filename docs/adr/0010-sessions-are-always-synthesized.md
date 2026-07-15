# Every session is synthesized; harvested traffic informs authoring, it is never replayed as-is

The original v2 design (ADR-0001, "testing unit is a session") assumed two kinds of session: harvested (a real Datadog trace-cluster, replayed as-is) and synthesized (agent-authored). Folding in the launchpad/rocket harness (ADR-0009) surfaced that this split doesn't hold: every session Sentry runs is executed as an agent-authored Playwright script, whether or not real traffic informed it — there's no path where a raw trace gets fed straight into the target un-authored.

We're collapsing to a single [[session]] concept: always a Playwright script, always produced by [[session synthesis]]. Real Datadog traffic doesn't disappear — it becomes one of three [[synthesis source]]s (alongside a data catalog crawl and a public-interface crawl) that a session-authoring agent draws on, rather than something executed directly.

## Consequences

- The [[session corpus]] stops being "the runtime test suite." It's cached traffic *records*, used for two things: [[validation gate]] ground truth, and synthesis material. Nothing in the corpus is itself executed.
- Coverage for a target with no (or thin) production traffic is no longer a corner case — data-catalog- and crawl-based synthesis are first-class sources for exactly that situation, not a v2+ stretch goal.
- [[User persona]] becomes explicit for every session (an authored script needs one to run as), not implicit-only-for-synthesized as originally scoped.

## Rejected

- Keeping harvested replay as a distinct execution path alongside synthesis — would mean building and maintaining two separate runtime mechanisms (raw replay vs. Playwright execution) for what's ultimately one job: run something against the target and check it.
