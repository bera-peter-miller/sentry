# Target-specific session-authoring tooling manages its own clone of the target's repos, not a developer's working checkout

When [[session synthesis]] needs to write generated specs directly into a target's own e2e suite structure (reusing its page objects/helpers/fixtures), it does so in a dedicated managed clone — a plain `git clone` on a floating branch, pulled fresh on every run — rather than pointing at a developer's real local working checkout of that target's repo.

Pointing at a developer's real checkout would risk writing generated spec files into a tree someone has uncommitted changes in, or that's currently on an unrelated feature branch — silent, confusing damage to someone else's in-progress work. If a generated session earns a permanent spot in the target's real e2e suite, that's a normal human-reviewed PR against the real repo — the managed clone is not where developers do their own work on that target.
