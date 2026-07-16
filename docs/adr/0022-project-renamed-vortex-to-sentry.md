# Project renamed from "Vortex" to "Sentry"

The project is renamed from "Vortex" to "Sentry," effective in `CONTEXT.md` and the ADR set. "Sentry" was the harness's original working codename in `api-correctness-tester` before it was retired when the harness was folded in (see [ADR-0009](0009-vortex-subsumes-the-launchpad-rocket-harness.md)) — its return here as the merged project's actual name is a deliberate choice made independently in this later naming discussion, not a revival of that old codename; ADR-0009 has a note explaining the coincidence.

## Why

"Sentry" collides with `sentry.io`, a large, well-known error-tracking/monitoring company in an adjacent problem space — normally disqualifying on its own. It's accepted here because Sentry is deployed fully self-hosted, inside the target org, with no SaaS component ([ADR-0008](0008-self-hosted-only.md)) — there's no public-facing brand to confuse with the commercial product. Weighed against that low practical cost, the name carries real history: it's the harness's own original name, restored now that the harness is a first-class part of this project rather than folded in as raw mechanics under someone else's vocabulary.

## Considered options

- **Vortex-family synonyms** (Maelstrom, Gyre, Whirlwind, Squall, Eddy) — evaluated for evoking the original "vortex" swirling-motion image without the exact-word collision risk `Vertex`/`Tempest`/`Twister`/`Torrent` carried. Passed over once the naming criteria shifted to capturing the project's two core capabilities (synthesis + trial) rather than continuing the original word's imagery.
- **Synthesis-and-trial metaphors** (Kiln, Crucible, Alloy, Gauntlet) — each names both halves of what the project does: combining raw material from multiple [[synthesis source]]s, then subjecting the result to a real trial. Kiln was the strongest fit (echoes the project's own [[hardening lifecycle]] term directly) but ultimately passed over in favor of Sentry.
- **Forge** — fit the synthesis-and-trial metaphor well but was rejected outright: Atlassian Forge is a live, actively-marketed developer platform, a direct current collision rather than a historical/defunct one.

## Consequences

- All "Vortex" mentions in `CONTEXT.md` and `docs/adr/*.md` (0001–0021) are updated to "Sentry." Historical ADR content is otherwise left as originally written — this is a naming update, not a reopening of past decisions (contrast with a real reversal, e.g. [ADR-0021](0021-v1-fixed-persona-pool-v2-user-controller.md), which supersedes rather than edits).
- `README.md` and the pre-v2-pivot POC docs (`docs/tech-debt.md`, `docs/scip-*.md`, `docs/vortex-demo-handout.md`, etc.) are **not** updated as part of this rename — they already describe the superseded pre-v2 positioning (per ADR-0009) and need a substantive content rewrite, not a word swap. Left as a known follow-up.
- Renaming the repository directory, git remote, or any package/deployment identifiers is explicitly out of scope here — this ADR covers the domain-model documentation only. Renaming infrastructure-level identifiers is a separate, more disruptive decision to make deliberately if and when it's needed.
