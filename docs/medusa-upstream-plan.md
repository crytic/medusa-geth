# Release-driven Geth upgrades

## Initial decision

Keep Medusa and medusa-geth in separate repositories. Test the candidate fork
inside a pinned Medusa checkout before accepting an upgrade. A monorepo gives
atomic consumer changes, but does not remove upstream merge conflicts and makes
mirroring Geth's root tree harder. Reconsider it if coordinated API changes become
the normal case after the initial catch-up.

The initial target is Geth **v1.17.10**, commit
`1df30b18d9ed35ee9d28ffd4648442c2204554ad`. The input fork is
`eth-v1.15.5` at `b162a9edb4bb`, including the April 2026 SetCode cloning fix.
The Medusa baseline is `b86c3bbafb9e80f7dcb09533006ecb15dbbbdc98`; the prepared
compatibility pin is `afb63ba132a5b1cbd9139d6a6a10540c859208c6` (publish this
companion branch before hosted CI can check it out).
This is an upgrade from the Geth March 2025 baseline, not a claim that the fork
has received no maintenance since then. The compatibility port retains Medusa's
current Prague execution rules; activating newer protocol rules requires its own
behavior review and tests.

## Branches and automation

The existing `main` is documentation-only. Do not merge Geth into it implicitly.

| Branch | Purpose |
| --- | --- |
| `main` | Trusted release watcher, publication controls, and documentation |
| `upstream-release` | Exact unmodified upstream release commit |
| `geth-source` | Geth plus Medusa changes, with original upstream module paths |
| `eth-latest` | Generated consumable fork with `github.com/crytic/medusa-geth` paths |

Retain historical version branches. Establish `geth-source` from the current fork
by undoing only its module-path rewrite, then merge the exact upstream release.
Generate the consumer branch with a deterministic rewrite. This avoids repeating
large import-path conflicts and accidentally mixing upstream and fork Go types.

`wei/pull` accepts branch sources, not a latest-release selector. This repository
is not registered as a GitHub fork, so mirror releases into a same-repository
branch. Configure Pull with `base: geth-source`, `upstream: upstream-release`,
and `mergeMethod: none`. Never use its default hard reset on the customized branch.

A scheduled/manual watcher enumerates stable releases, imports their Git objects,
and advances the mirror only when the preceding release has been integrated.
Process newer releases in order. An older maintenance release is not a downgrade
target; prereleases are excluded. Polling provides eventual detection, not an
instant guarantee. A webhook relay can reduce latency later.

Pull opens the update PR. It does not fix conflicts or run a skill. A maintainer
or separately configured agent uses `.agents/skills/upgrade-geth/SKILL.md` for
conflicting or API-changing updates. Resolve conflicts on a branch based on
`geth-source`; never put local fixes on the mirror.

## Acceptance checks

1. Record exact upstream, source, and downstream commits. Verify the upstream
   release is an ancestor of the source candidate.
2. Compile Geth packages and run VM/state/transaction regression tests, including
   Medusa's extra precompiles, code-size overrides, code-address overrides,
   caller changes, forked state, and SetCode byte-slice ownership.
3. Generate the consumer tree and reject leftover upstream Go imports. Check out
   the pinned Medusa revision and replace its `github.com/crytic/medusa-geth`
   requirement with the candidate directory. Verify `go list -m` resolves there.
4. Install Medusa's actual compiler tools: solc-select / solc 0.8.28,
   crytic-compile, Slither, and its Hardhat fixture dependencies. Run the full
   `go test ./...` suite on Linux, macOS, and Windows. Include race tests on Linux
   and record any existing network-dependent skips distinctly.
5. For API-changing upgrades, prepare a coordinated Medusa branch, pin its SHA
   in the candidate configuration, and rerun both repositories. Do not replace
   a failing downstream check with an unpinned checkout of Medusa master.
6. Inspect Medusa's vendored transaction application logic and tracer semantics;
   successful compilation alone does not prove equivalent execution.

Only publish a normalized consumer revision after the required checks pass for
the exact source and downstream revisions. Then update Medusa to the published
fork commit/pseudo-version and rerun its CI without a local replacement. Preserve
the previous pin as the rollback path. No automatic merge is enabled initially;
it can be enabled after the checks and branch protections are established.

## Implementation sequence

- [x] Inspect fork history, custom changes, consumer, and Pull/reference skill.
- [x] Select immutable upstream release and isolate both working trees.
- [x] Restore source module paths and resolve the upstream merge.
- [x] Port required downstream APIs and add state/tracer regressions.
- [x] Complete the full downstream and upstream verification runs.
- [x] Add release watcher, Pull configuration, consumer generation, and CI.
- [x] Write and validate the upgrade skill against this actual upgrade.
- [x] Review changes and record verification evidence and remaining limitations.
- [ ] Publish branches/configuration, install or configure Pull, configure the
  release-publisher App credentials and required status checks, and run a live
  end-to-end release rehearsal. These are activation steps, not implied by
  merely adding workflow files.

## Deployment constraints

The watcher and trusted publication workflow must exist on `main`, while the
compatibility workflow and upgrade metadata must also exist on `geth-source`.
An App token should import upstream commits and generate events that start CI;
grant Contents/Workflows write only to the trusted publishing workflow. Test
untrusted pull requests with read-only permissions and no publisher secrets.
Do not run imported upstream workflows with publishing credentials.

Pull's hosted app installation page was unavailable during inspection; verify an
existing installation or self-host it before claiming the system is operational.
Do not substitute a different bot silently. A skill is a reusable procedure;
unattended conflict repair additionally needs an explicitly configured runner.

## Sources

- https://github.com/wei/pull
- https://github.com/wei/pull/blob/master/src/utils/schema.ts
- https://github.com/crytic/echidna/blob/master/.agents/skills/upgrade-hevm/SKILL.md
- https://github.com/ethereum/go-ethereum/releases/tag/v1.17.10
- https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows


## Local verification (2026-11-29)

- Geth: `make all`, the separate keeper example build, full
  `go run build/ci.go test -p 4` (including execution-spec fixtures), lint,
  generated-code/module checks, and forbidden-dependency checks all passed
  with Go 1.27.1 on Linux. Custom VM/state regressions also passed independently.
- Medusa companion `afb63ba132a5b1cbd9139d6a6a10540c859208c6`: complete suite
  passed against the normalized candidate with Go 1.27.4 on Linux. Chain,
  events, and execution-tracer race checks passed. No local replacement was
  committed; the old public fork pin remains until coordinated publication.
- Bounded multiworker race tests fail on both candidate and unchanged baseline.
  CI retains these as visible, non-blocking diagnostics. The unchanged baseline
  also had an intermittent Hardhat fixture failure whose isolated retry passed.
- Eight automation invariant tests, workflow syntax validation, skill validation,
  and independent code/skill reviews completed successfully.
- macOS, Windows, hosted workflow execution, and Nix vendor-hash verification
  have not run locally. The workflow requires the platform checks before
  publication; Nix and the final public dependency pin follow publication.
- No branches have been pushed to GitHub and no App, secrets, or branch rules
  have been installed. See the deployment runbook for the activation sequence.

Detailed local logs are retained in
`/home/anish_naik/medusa-upgrade-evidence`. The companion's
`docs/geth-upgrade.md` records its temporary-module verification commands and
known baseline failures.
