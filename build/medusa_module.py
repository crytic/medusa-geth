#!/usr/bin/env python3
"""Export the staged Geth source as a Medusa module in a new directory."""

import argparse
from pathlib import Path
import subprocess


def export_module(destination):
    root = Path(__file__).resolve().parent.parent
    destination = destination.resolve()
    if destination == root or root in destination.parents:
        raise ValueError("choose a directory outside the source tree")
    destination.mkdir(parents=True)
    # Export only tracked files, excluding build artifacts and submodule contents.
    subprocess.run(
        ["git", "checkout-index", "--all", f"--prefix={destination.as_posix()}/"],
        cwd=root,
        check=True,
    )
    upstream = b"github.com/ethereum/go-ethereum"
    fork = b"github.com/crytic/medusa-geth"
    if (destination / "go.mod").read_bytes().splitlines()[0] != b"module " + upstream:
        raise ValueError("expected a Geth source checkout")
    for path in destination.rglob("*"):
        if path.is_symlink() or not path.is_file():
            continue
        # Include the keeper module, code generator inputs and golden Go files.
        if path.name == "go.mod" or path.name.endswith(
            (".go", ".go.tpl", ".go.txt", ".in.txt", ".out.txt", ".proto")
        ):
            data = path.read_bytes()
            if upstream in data:
                path.write_bytes(data.replace(upstream, fork))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=Path)
    export_module(parser.parse_args().destination)
