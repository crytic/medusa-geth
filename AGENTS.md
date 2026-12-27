# Upgrading medusa-geth and Medusa

Keep the fork small. Every change to Geth should serve Medusa.
Maintain both guides on `main`.

1. **Merge upstream.** Branch from the latest `origin/geth-source`.
   Record the previous and target Geth release SHAs. Verify the upstream tag
   and merge the target commit with history intact. Keep upstream Go paths.
   Follow the source checkout’s build, lint and test instructions.
2. **Check the patches.** Compare `git diff <old-sha> origin/geth-source`
   with `git diff <new-sha> HEAD`. Account for every difference against
   [PATCHES.md](./PATCHES.md). Test each behavior. Adapt or retire patches
   when upstream changes warrant it. Explain additions, changes and removals
   in the PR, including their impact. Update the reference on `main` as needed.
3. **Adapt Medusa.** Review new execution rules and enable the latest
   supported fork. Test observable behavior, including replay and rollback.
   Document changes that affect campaigns.
4. **Publish and pin.** From a clean source commit, run
   `python3 build/medusa_module.py ../candidate`. Publish the generated tree
   on a separate, durable branch. Pin its pseudo-version in Medusa, refresh
   `go.sum` and the Nix vendor hash, and verify the published module matches
   the export. Regenerate and repin after code changes. Never commit a
   `replace` directive in Medusa.
5. **Open linked PRs** against `geth-source` and Medusa’s `master`. Pin the
   Medusa PR commit in the fork’s compatibility workflow. Verify Geth tests
   and the Nix build. Test Medusa on Linux, macOS and Windows against both
   the export and the published dependency. Report failed or missing checks.
   Request a merge commit for the fork before merging Medusa.
