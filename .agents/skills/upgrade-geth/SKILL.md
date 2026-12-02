---
name: upgrade-geth
description: Use when upgrading medusa-geth to a Geth release, resolving an upstream-update PR, or adapting Medusa to a new fork revision.
---

# Upgrade Geth for Medusa

Run from the medusa-geth source checkout. Read
`docs/medusa-upstream-plan.md` and `.github/medusa-upstream.json` for the branch
model, current release, pinned consumer, and acceptance checks. The default
`main` branch is documentation/control code; the maintained source branch is
`geth-source`. Historical `eth-v*` branches contain generated module paths.

## Select and isolate

1. Honor a requested release or commit. Otherwise resolve the newest supported
   stable release from `ethereum/go-ethereum`, excluding drafts/prereleases.
   Resolve its tag to a full commit SHA once and record the old/new tag and SHA.
   A release on an older maintenance line must not downgrade the current source.
2. Inspect `git status`, `git worktree list`, local instruction files, and both
   repositories' Go configuration. Check `GOWORK`, `GOFLAGS`, and all `replace`
   directives; hidden local overrides invalidate dependency verification.
   Use isolated branches if current checkouts contain unrelated work.
3. Fetch the selected tag with `git fetch --no-tags` into a namespaced local
   ref. Do not push upstream tags to this fork. Verify the tag resolves to the
   recorded SHA before merging.

## Merge source, preserve fork behavior

Merge the recorded upstream SHA into a branch based on `geth-source`, retaining
both histories. Never hard-reset the customized source branch. A conflicting
Pull PR is repaired on this integration branch, not on `upstream-release`.
The mirror must remain an exact upstream commit.
The release watcher may roll this dedicated mirror onto a divergent newer
release only after verifying the previous mirror is an ancestor of
`geth-source`. It uses `--force-with-lease` with the exact observed mirror SHA,
so concurrent updates are rejected and the previous release remains reachable
through source history. This exception applies only to `upstream-release`;
source and consumer branches use ordinary pushes.
Open a replacement integration PR and preserve the upstream merge ancestry
when merging it (do not squash or cherry-pick away that ancestry). Supersede the
original conflicting bot PR after the integration merges; the mirror is then
an ancestor of `geth-source` and the release watcher can advance.

For a historical branch bootstrap, first undo its module-path rewrite in a
separate local commit. Import ordering may also have changed during the original
rewrite; identify that noise independently of behavioral patches. Keep original
`github.com/ethereum/go-ethereum` paths in source. Consumer paths are generated
after integration, including newly added imports and nested Go modules.

Compare fork-specific changes against their original upstream base, including
fixes committed **after** the old module rewrite. In particular, retain and test:

| Contract | Required behavior |
| --- | --- |
| `vm.ConfigExtensions` | Extra precompiles; optional deployed/init code-size override; code-address override |
| `Contract.SetCaller` | Prank/impersonation changes the executing caller |
| `ForkStateDb` | Lazy remote account/storage reads, correct committed values, snapshots and reverts |
| `SetCode` | State owns its bytecode; caller mutation cannot corrupt snapshots |

Inspect new upstream call sites rather than mechanically restoring removed
checks. Upstream may move code-size limits, change gas accounting, merge the
interpreter into EVM, add tracing reasons, or change StateDB interfaces. An
embedded StateDB method can satisfy an interface while bypassing forked reads.
New combined storage getters need explicit fork-aware implementations and
regressions for repeated access, writes, snapshots, and transaction boundaries.
With extensions disabled, ordinary Geth behavior must remain intact.

## Activate the latest execution rules

Medusa follows the newest named execution fork implemented by the selected Geth
release. Audit the release's fork list, `AllDevChainProtocolChanges`, opcode
selection and precompiles; a successful API port must not silently keep older
rules. Complete prerequisite fork activation: in v1.17.10 the dev configuration
enables Bogota but omits Amsterdam, although Bogota inherits Amsterdam opcodes.
Keep Medusa's chain ID stable. UBT is an alternate state backend, and BPO entries
are blob schedules; neither is a reason to enable every timestamp blindly.

Review the block context and transaction adapter whenever rules advance. Supply
new context fields (for example state-byte cost and slot number), retain block
gas dimensions across transactions, distinguish charged receipt gas from block
gas, and preserve context on clone/replay. Adapt automatic transaction budgets
to the selected rules and handle rejected transactions without corrupting state.

Run Medusa's compact execution regressions for current gas/refund/storage costs,
latest opcode and precompile activation, transient rollback/reset, and custom
creation limits. Audit any new execution timestamp caught by the configuration
regression before accepting an update. Derive new expectations from the pinned
upstream rules; do not merely replace failing numbers with observed output.

## Test the actual consumer

Check out the exact configured Medusa commit in a separate directory. Generate
a normalized candidate with the repository's `scripts/medusa-*` helper. Replace
the fork dependency only inside the disposable Medusa test checkout:

```sh
go mod edit -replace=github.com/crytic/medusa-geth=/absolute/path/to/consumer
go mod tidy
GOWORK=off go list -m -json github.com/crytic/medusa-geth
GOWORK=off go test -count=1 ./...
```

Verify `Replace.Dir` points to the candidate and no downloaded upstream module
is accidentally satisfying fork imports. Set up external tools from Medusa CI,
including solc 0.8.28, crytic-compile, Slither, and Hardhat fixture dependencies;
consult its workflow if versions have changed. Run a baseline against the old
dependency before attributing test failures to the upgrade.

If Medusa needs adaptations, change a companion branch and test that exact
revision. Inspect `chain/vendored/apply_transaction.go` against upstream receipt,
gas, finalisation, and tracing semantics. Preserve Medusa's deliberate special
behavior. Do not bypass a failure by skipping tests or switching to an unpinned
consumer branch. A local proposal may record the companion commit, but publish
that commit before activating the configuration in hosted CI. Report an
unpublished pin as a deployment dependency.

Run the required build/test/lint/generated-code checks from `AGENTS.md`, plus
focused fork regressions. The compatibility workflow must pass on Linux, macOS,
and Windows before stable publication; local Linux success is not evidence for the
other platforms. Record compiler versions, executed checks, failures, and skips.
Remote RPC tests require their external fixtures; report unexecuted cases.

## Publish and update the pin

Review the custom delta relative to the selected release and check merge
ancestry with `git merge-base --is-ancestor`. Update upstream metadata and the
consumer pin together with required compatibility changes. Format changed files
and inspect `git diff --check`; leave generated executables out of commits.

When API changes make a companion incompatible with the previous module, publish
an isolated generated preview branch and pin its immutable commit in the
companion PR. Verify that its code matches the normalized source candidate,
restore Medusa's explicit dependency minimums after `go mod tidy`, refresh Go
checksums and the Nix vendor hash, and run ordinary Medusa CI without any
replacement using its pinned compiler. Do not leave a companion PR depending
on an old module merely because replacement-based compatibility checks pass. Preview publication does
not advance `eth-latest` or satisfy the stable publication gates below.

Only the trusted publication workflow may advance `eth-latest` after checks
pass for the exact source SHA. It generates the module rewrite and preserves
consumer branch history. After publication, update Medusa's dependency to the
published fork commit/pseudo-version, remove the local replacement, refresh its
Go checksums and Nix vendor hash as applicable, and run Medusa CI again. Retain
the previous consumer pin for rollback.

Report source/consumer/Medusa branches and commits, old/new Geth revisions,
custom behavior covered, precise verification, and any activation work left.
Adding workflow files is not installing Pull or configuring its credentials.
Pull opens branch-sync PRs; it does not invoke this skill. Unattended conflict
resolution requires a separately configured agent runner.

Reference: [Echidna's upgrade-hevm skill](https://github.com/crytic/echidna/blob/master/.agents/skills/upgrade-hevm/SKILL.md).
