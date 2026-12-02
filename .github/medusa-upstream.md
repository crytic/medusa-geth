# Release automation setup and operation

The files in this change prepare automation; they do not install an App, create
secrets, change branch rules, or enable unattended merging.

## Branches and bootstrap

| Branch | Purpose |
| --- | --- |
| `main` (default) | Trusted automation/configuration and documentation |
| `geth-source` | Reviewed merges, with the original upstream Go module path |
| `upstream-release` | Raw upstream stable release mirror; automation owns this ref |
| `eth-latest` | Generated consumable module; existing history is preserved |

1. Complete the initial upgrade to the configured baseline release and its
   coordinated Medusa compatibility changes. Keep their exact SHAs in the review.
2. Copy `.github/pull.yml`, `.github/medusa-upstream.json`, this runbook,
   `.github/workflows/medusa-*.yml`, and `scripts/medusa-*.py` to `main`.
   Retain the compatibility workflow, config and helpers on `geth-source` too.
   The publisher fails closed unless the normalization helper in the tested
   source commit is byte-for-byte identical to the trusted helper on `main`.
3. Advance `geth-source` to the reviewed upgrade. The existing `eth-latest`
   branch must exist before automatic publication; publication never recreates
   its history; initialize it from the previous tested fork branch. Initialize
   `upstream-release` at the configured raw baseline SHA if it is absent. Do not
   place hand-maintained changes on either generated branch.
4. Update `medusa_sha` to an immutable **published** Medusa commit that supports
   this upgrade. The prepared config pins companion commit
   `94f561e6d4ccb62ada9b735e87f0fc7e78d9062e` on the published Medusa branch
   `dev/geth-v1.17.10`, executing the latest bundled fork with its regressions.
   It pins preview module `9d2877b086e5cdac8155d13018ae3436cae81471`, generated
   from reviewed source `3be3ad91c30db6a29bed8e3b3d7ab6c3e95948f1`, so ordinary
   Medusa CI downloads a real module without a replacement. Future companion
   pins must also be published before hosted runners can check them out.
5. Create a GitHub App installed only on `crytic/medusa-geth` with Contents write
   and Workflows write permissions. The latter is needed to import upstream
   commits containing workflow files. Set repository variable `UPSTREAM_APP_ID`.
6. Create environment `medusa-upstream-publisher`, allow deployment **only from
   `main`**, and store `UPSTREAM_APP_PRIVATE_KEY` as an **environment secret**.
   Do not put that key in repository secrets. Both privileged jobs run trusted
   `main` workflows. Candidate and raw mirror workflows cannot enter this
   environment. Keep the repository's default `GITHUB_TOKEN` read-only.
7. Install/configure [Pull](https://github.com/wei/pull) only after `pull.yml` is
   present on the default branch. Its no-config default is a hard reset and is
   unsuitable here. Check hosted installation availability; if unavailable,
   self-hosting Pull needs its documented Deno/MongoDB/Redis deployment.
8. Protect `geth-source` against force pushes and require review plus every
   `Medusa compatibility` job: `inputs`, `geth`, `generated-and-lint`, and all
   `downstream` matrix jobs (`ubuntu-latest`, `macos-26`, `windows-latest`).
   Confirm the exact displayed status names after the first hosted run. Restrict
   writes to `eth-latest` and `upstream-release` to the publishing App. Allow
   that App to force-update **only `upstream-release`**, for leased release-line
   rollovers; keep force pushes disabled on source and consumer branches. The App
   does not need permission to bypass source review.

Complete the environment secrets and branch rules before the bootstrap push
whose successful CI should publish. If its push-triggered CI already ran before
setup finished, rerun that same push run after setup. A `workflow_dispatch` compatibility test
run deliberately cannot trigger publication; select `geth-source` as its ref
because `main` is the control branch.

The Pull App has separate installation permissions from the publishing App.
`mergeMethod: none` creates update PRs automatically while retaining review.
After the baseline upgrade and a successful hosted rehearsal, changing
`mergeMethod` to `merge` allows conflict-free updates to merge when required
checks pass. Configure branch protection first; `mergeUnstable: false` alone
is not a substitute for required checks. Required human reviews keep this as
an automated-PR workflow until a reviewer approves. Preserve merge commits so
the watcher can verify upstream ancestry.

Automatic conflict resolution needs an explicitly configured agent runner using
`.agents/skills/upgrade-geth/SKILL.md`; adding a skill does not schedule an agent.

## Release selection and recovery

The watcher runs every six hours and supports manual dispatch on `main`. It
paginates published releases, excludes drafts/prereleases, resolves tags to exact
commits, and selects the next version above the newest release already integrated
into `geth-source`. Old maintenance releases after a newer release are ignored;
they are not downgrades. The baseline tag/SHA is a verified lower bound, not an
assumption that the source branch remains at that version.

Only one release is pending at a time. `upstream-release` must be an ancestor of
`geth-source` before the watcher advances it. Conflicting Pull PRs require the
upgrade skill on a separate source integration branch. Keep the mirror raw.
GitHub does not run normal pull-request workflows for a conflicted merge; resolve
conflicts and push an integration branch to obtain a runnable candidate.

Geth maintenance and feature release lines can diverge. The watcher advances
**only `upstream-release`** with
`--force-with-lease=refs/heads/upstream-release:<observed SHA>`. Before doing so,
it verifies that the old mirror is reachable from `geth-source` and selects a
version strictly above the newest integrated release. Thus a release-line rollover
retains old release history in source, and any intervening mirror update causes
the explicit lease to fail. Initial mirror creation uses an empty expected SHA,
so a concurrent branch creation also fails instead of being overwritten.

`geth-source` merges and `eth-latest` publication continue to use ordinary pushes.
On lease rejection, rerun the watcher to inspect fresh source and mirror state;
never replace the explicit lease with an unconditional force push.

Scheduled Actions can be delayed and can disable after 60 inactive days. Monitor
watcher failures/inactivity and retain manual dispatch; this is polling, not an
instant cross-repository release webhook. The hosted Pull service adds its own
polling delay. See [GitHub event behavior](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows).

## Verification and publication

The execution fixtures occupy about 14 GiB before Go caches and test databases.
The geth job reclaims unused SDKs only on disposable GitHub-hosted runners and
requires 30 GiB free before tool/cache setup. If that preflight fails, use a
runner with more disk; self-hosted runner SDKs are never removed. GitHub's
[standard runner budget](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)
is only 14 GB, so do not remove this capacity check when changing runner images.

PR CI builds geth commands and the separate keeper example module, runs the full upstream suite with submodules and
execution-spec fixtures, and runs lint/generated-code/dependency checks. Generation
uses Go 1.27.1 because upstream documents an export-format incompatibility in newer
Go versions. Downstream checks use Medusa's Go version and compiler version from
config, Python 3.13, and Node 18.15.

Each downstream job checks out the pinned Medusa commit, copies tracked candidate
source into a disposable normalized module, replaces `github.com/crytic/medusa-geth`
with that local path, refreshes the candidate dependency graph, verifies the
resolved replacement, builds, and executes `go test -count=1 -timeout=30m -p 2 -json ./...`.
`GOWORK` and `GOFLAGS` cannot silently redirect or filter these tests. Linux also
requires passing race checks for chain, events, and execution tracing. Bounded
multiworker deployment/trace cases run as explicitly non-blocking diagnostics:
the unchanged Medusa baseline and candidate both reproduce races in corpus
selection, worker shutdown, and test-status handling. Their failures appear in
the job summary and separate artifact; they are not reported as passing. Repair
those races before promoting this diagnostic to a required gate. The full
ordinary suite still runs the high-iteration fuzzing cases.

Downstream jobs allow 90
minutes for setup, the full suite and race checks. Test commands clear inherited
`NO_COLOR` so the logging suite can test its own color configuration. Artifacts retain source/Medusa SHAs, effective module
selection, generated module files and test events. Solidity tools currently follow
Medusa's unpinned tool-install policy; the job logs their resolved versions.

A successful **push** CI run on `geth-source` triggers publication. PR and manually
dispatched test results cannot publish. The trusted `main` workflow checks that the
source branch still points at the tested SHA, rejects helper drift, installs the
tested source tree over an `eth-latest` checkout, rewrites the Go module path,
commits with the previous publication as parent, and performs a normal push.
It executes no source-branch scripts and consumes no workflow artifacts.

When an upgrade needs coordinated Medusa API changes, publish a generated
preview on an isolated branch such as `dev/geth-v1.17.10-module` and pin its
immutable commit in the companion PR. Verify it matches the normalized source,
restore explicit dependency minimums after tidying, refresh the Nix vendor hash,
and require ordinary Medusa CI with no local replacement. This breaks the
cross-repository review dependency without advancing `eth-latest` or changing
its trusted publication gates.

After publication, update Medusa's dependency to the resulting `eth-latest` commit
in its own reviewed PR and run its usual CI. This final dependency bump is not
performed by these workflows. Until then, released Medusa keeps its previous pin.

For local invariant checks:

```sh
python3 scripts/medusa-upstream-test.py
python3 scripts/medusa-upstream.py watch  # read-only remote operations; no push
```

Run `normalize` and `medusa-test.py` only with disposable checkouts:

```sh
python3 scripts/medusa-upstream.py normalize --source . --destination /tmp/geth-candidate
cd /tmp/medusa-candidate
python3 /path/to/geth-source/scripts/medusa-test.py \
  --geth /tmp/geth-candidate --source /path/to/geth-source
```
