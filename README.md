# medusa-geth

Medusa uses this [go-ethereum](https://github.com/ethereum/go-ethereum) fork
for cheat codes, deployment overrides and RPC-backed fuzzing.

## Maintaining the fork

- `main` holds the [upgrade instructions](./AGENTS.md) and [patch history and expected behavior](./PATCHES.md).
- `geth-source` holds Geth with Medusa’s changes and upstream Go import paths.
- Generated release branches use `github.com/crytic/medusa-geth` imports.
  Keep published commits reachable for projects pinned to them.

## Contributing

Changes must support [Medusa](https://github.com/crytic/medusa).
File issues in [Medusa’s issue tracker](https://github.com/crytic/medusa/issues).
Only approved contributors can push branches. Target fixes at the latest
source branch. Historical releases remain available for compatibility.

## License

Each fork retains the upstream go-ethereum licenses.
