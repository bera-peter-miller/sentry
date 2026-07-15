# Hard errors (5xx, panics, console errors) are caught by an always-on baseline check, not scoped out as a non-target

The original v2 design (ADR-0003) explicitly excluded hard errors from Sentry's targets, on the assumption that unit/integration tests already catch them. Folding in the launchpad/rocket harness's v1 scope (which targets hard failures + frontend/backend consistency as its *primary* signal, deferring only semantic ground-truth checking) forced the question directly: a customer-reported production 5xx is proof that assumption doesn't hold universally, and as scoped, Sentry had no mechanism that would catch such an error even if it replayed the exact session that produced it — the [[invariant]] model is entirely authored, so an un-anticipated hard error simply passes through unflagged.

We're adding a [[baseline check]]: an unconditional, unauthored check for hard failures that runs on every [[session]], sitting inside the [[oracle]] next to (but architecturally separate from) the authored [[invariant]] set. It skips the [[validation gate]] entirely — there's nothing to validate; a crash is a crash regardless of confidence tier.

## Consequences

- `Confidence tier` gains a `structural` value for baseline-check findings — always maximally trusted, same footing as `schema`.
- A new **Consistency** invariant shape (frontend/backend correlation via request-id) is added to the authored DSL to cover the *quiet*-mismatch case the baseline check doesn't catch (nothing crashed, but the two sides disagree).
- `Regression`'s "hard errors already caught elsewhere" non-target claim is removed rather than merely narrowed — it wasn't reliably true even for harvested-traffic-derived sessions.
