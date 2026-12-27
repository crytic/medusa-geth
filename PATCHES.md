# Medusa fork behaviors

Use the linked commits for context. Review behavior on each upgrade.
When Geth changes a behavior, record what changed, why, and what Medusa
users will observe. Keep a regression test for the resulting behavior.

| Behavior to check | Historical reference |
| --- | --- |
| Cheat codes resolve as additional precompiles. Built-in precompiles take precedence. | [63596c076](https://github.com/crytic/medusa-geth/commit/63596c076516ee8a3aee6f930e8334eb546401a7) |
| The size override covers runtime code and initcode for top-level creation, `CREATE` and `CREATE2`. With it off, upstream limits apply. Gas charges still apply. | [63596c076](https://github.com/crytic/medusa-geth/commit/63596c076516ee8a3aee6f930e8334eb546401a7), [3c6a08db6](https://github.com/crytic/medusa-geth/commit/3c6a08db6621f11299f94831c75e46a2578e52f2) |
| An initcode hash can redirect one `CREATE`. Later deployments use the normal address. | [0df0ad9d3](https://github.com/crytic/medusa-geth/commit/0df0ad9d3faf263309a713abf2abcd9cda90d501) |
| RPC-backed state loads on demand. Local writes, including zeroes, take precedence until reverted. | [e79dc4c7e](https://github.com/crytic/medusa-geth/commit/e79dc4c7ebc1ccd503b5ab468361581fa724e83f) |
| Pranks can change and restore the active frame’s caller. Coverage can identify the code being executed. | [6846a6f7e](https://github.com/crytic/medusa-geth/commit/6846a6f7ed293fa4b31450bed6bfc57a2bc9d334), [#11](https://github.com/crytic/medusa-geth/pull/11) |
| Mutating the input buffer after `SetCode` cannot change stored bytecode or invalidate its hash. | [ec36bc77b](https://github.com/crytic/medusa-geth/commit/ec36bc77b8d953b2c762da8262d22feea03cd1a4) |
| A first write to a remote slot uses its original value for gas and refunds. Delegation preserves unread storage. Reverting a later transaction preserves earlier writes. | [#11](https://github.com/crytic/medusa-geth/pull/11) |
| Tracer reads leave execution state and block access tracking unchanged. | [#11](https://github.com/crytic/medusa-geth/pull/11) |

## Open gaps at the v1.17.12 review

- A block commit can cause a cleared remote slot to reappear. Check across
  block boundaries as well as within a block.
- A failed tracer-only RPC lookup can still abort the execution state’s commit.
