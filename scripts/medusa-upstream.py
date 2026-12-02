#!/usr/bin/env python3
"""Release mirroring and deterministic module-path normalization.

Run `python scripts/medusa-upstream-test.py` for offline checks.
GitHub writes require `watch --push` or the `publish` command. Run publication
only from the trusted default-branch workflow after successful source push CI.
The existing eth-latest branch must be bootstrapped before publication.
"""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

UPSTREAM_MODULE = 'github.com/ethereum/go-ethereum'
FORK_MODULE = 'github.com/crytic/medusa-geth'
UPSTREAM_URL = 'https://github.com/ethereum/go-ethereum.git'


def run(*args, cwd=None):
    return subprocess.check_output(args, cwd=cwd, text=True).strip()


def git(repo, *args):
    return run('git', '-C', str(repo), *args)


def version(tag):
    match = re.fullmatch(r'v(\d+)\.(\d+)\.(\d+)', tag)
    if not match:
        raise ValueError(f'Expected a stable vMAJOR.MINOR.PATCH tag: {tag!r}')
    return tuple(map(int, match.groups()))


def validate_sha(sha):
    if not re.fullmatch(r'[0-9a-f]{40}', sha):
        raise ValueError('Expected an immutable 40-character commit SHA')
    return sha


def release_tags(releases, baseline):
    tags = set()
    for release in releases:
        tag = release.get('tag_name', '')
        if release.get('draft') or release.get('prerelease'):
            continue
        try:
            if version(tag) > version(baseline):
                tags.add(tag)
        except ValueError:
            continue
    return sorted(tags, key=version)


def ancestor(repo, older, newer):
    result = subprocess.run(['git', '-C', str(repo), 'merge-base', '--is-ancestor', older, newer])
    if result.returncode not in (0, 1):
        raise RuntimeError('Could not verify Git ancestry')
    return result.returncode == 0


def require_consumed(repo, source, mirror):
    if mirror and not ancestor(repo, mirror, source):
        raise ValueError('Previous upstream-release has not been integrated; finish its PR first')


def push_mirror(repo, source, observed, target):
    """Move only the disposable mirror; old history must remain in source.

    The caller selects a version above the integrated floor. An explicit lease
    prevents overwriting any mirror change made since that selection, including
    branch creation races. Source and consumer publication never use force.
    """
    require_consumed(repo, source, observed)
    expected = validate_sha(observed) if observed else ''
    validate_sha(target)
    git(repo, 'push', f'--force-with-lease=refs/heads/upstream-release:{expected}',
        'origin', f'{target}:refs/heads/upstream-release')


def select_candidate(repo, releases, baseline, source):
    """Advance from the newest integrated version, ignoring older maintenance lines."""
    integrated = {tag for tag, sha in releases if ancestor(repo, sha, source)}
    floor = max([version(baseline)] + [version(tag) for tag in integrated])
    pending = [(tag, sha) for tag, sha in releases if version(tag) > floor]
    return min(pending, key=lambda release: version(release[0])) if pending else None


def normalize(root):
    """Rewrite source text only, preserving automation and binary bytes; idempotent."""
    root = Path(root)
    for current, dirs, files in os.walk(root, followlinks=False):
        dirs[:] = [d for d in dirs if d not in ('.git', '.github', '.agents', 'scripts', 'docs')]
        for name in files:
            path = Path(current) / name
            if path.is_symlink():
                continue
            raw = path.read_bytes()
            try:
                text = raw.decode('utf-8')
            except UnicodeDecodeError:
                continue
            if '\x00' not in text and UPSTREAM_MODULE in text:
                path.write_bytes(text.replace(UPSTREAM_MODULE, FORK_MODULE).encode('utf-8'))
    module = (root / 'go.mod').read_text().splitlines()[0]
    if module != f'module {FORK_MODULE}':
        raise ValueError(f'Unexpected module declaration: {module}')


def copy_source(source, destination):
    source, destination = Path(source).resolve(), Path(destination).resolve()
    if destination == source or source in destination.parents:
        raise ValueError('Destination must be outside the source checkout')
    if destination.exists():
        raise ValueError('Destination already exists; use a fresh temporary directory')
    destination.mkdir(parents=True)
    tracked = subprocess.check_output(['git', '-C', str(source), 'ls-files', '-z']).decode().split('\x00')
    for name in tracked:
        if not name:
            continue
        item, target = source / name, destination / name
        if item.is_dir() and not item.is_symlink():  # Gitlinks: upstream submodule fixtures are not Go source.
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        if item.is_symlink():
            target.symlink_to(os.readlink(item))
        else:
            shutil.copy2(item, target)
    normalize(destination)


def load_config(path):
    config = json.loads(Path(path).read_text())
    version(config['baseline_release'])
    validate_sha(config['baseline_sha'])
    validate_sha(config['medusa_sha'])
    return config


def watch(args):
    config = load_config(args.config)
    repo = Path(args.repo).resolve()
    git(repo, 'fetch', '--no-tags', 'origin', '+refs/heads/geth-source:refs/remotes/origin/geth-source')
    source = git(repo, 'rev-parse', 'refs/remotes/origin/geth-source')
    if not ancestor(repo, config['baseline_sha'], source):
        raise ValueError('geth-source does not contain the configured baseline upgrade')
    mirror = None
    if git(repo, 'ls-remote', '--heads', 'origin', 'upstream-release'):
        git(repo, 'fetch', '--no-tags', 'origin', '+refs/heads/upstream-release:refs/remotes/origin/upstream-release')
        mirror = git(repo, 'rev-parse', 'refs/remotes/origin/upstream-release')
    require_consumed(repo, source, mirror)
    if args.releases:
        releases = json.loads(Path(args.releases).read_text())
    else:
        pages = json.loads(run('gh', 'api', '--paginate', '--slurp',
                              'repos/ethereum/go-ethereum/releases?per_page=100'))
        releases = [release for page in pages for release in page]
    resolved = []
    for tag in release_tags(releases, config['baseline_release']):
        ref = f'refs/medusa-upstream/{tag}'
        git(repo, 'fetch', '--no-tags', UPSTREAM_URL, f'refs/tags/{tag}:{ref}')
        sha = validate_sha(git(repo, 'rev-parse', f'{ref}^{{commit}}'))
        resolved.append((tag, sha))
    candidate = select_candidate(repo, resolved, config['baseline_release'], source)
    if candidate:
        tag, sha = candidate
        print(json.dumps({'release': tag, 'sha': sha, 'source': source, 'push': args.push}))
        if args.push:
            push_mirror(repo, source, mirror, sha)
        return
    print('No unintegrated stable release newer than the baseline')


def publish(args):
    """Update generated branch without executing any candidate source scripts."""
    repo = Path(args.repo).resolve()
    sha = validate_sha(args.sha)
    if git(repo, 'status', '--porcelain'):
        raise ValueError('Publication requires a clean disposable checkout')
    git(repo, 'fetch', '--no-tags', 'origin', '+refs/heads/geth-source:refs/remotes/origin/geth-source',
        '+refs/heads/eth-latest:refs/remotes/origin/eth-latest')
    if git(repo, 'rev-parse', 'refs/remotes/origin/geth-source') != sha:
        raise ValueError('Source moved after CI; wait for CI on the current source commit')
    candidate_helper = subprocess.check_output(
        ['git', '-C', str(repo), 'show', f'{sha}:scripts/medusa-upstream.py'])
    if candidate_helper != Path(__file__).read_bytes():
        raise ValueError('CI and trusted publisher helpers differ; sync main and geth-source helpers and rerun CI')
    # Preserve published branch ancestry. Replacing its tree is intentional.
    git(repo, 'checkout', '-B', 'medusa-generated-publication', 'refs/remotes/origin/eth-latest')
    git(repo, 'read-tree', '--reset', '-u', sha)
    normalize(repo)
    git(repo, 'add', '-u')
    if git(repo, 'diff', '--cached', '--name-only'):
        git(repo, '-c', 'user.name=medusa-upstream[bot]', '-c',
            'user.email=medusa-upstream[bot]@users.noreply.github.com', 'commit', '-m',
            f'build: publish geth-source {sha}')
        git(repo, 'push', 'origin', 'HEAD:refs/heads/eth-latest')
    else:
        print('Generated branch already has the tested source tree')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='command', required=True)
    w = commands.add_parser('watch', help='Select one stable release; writes only with --push')
    w.add_argument('--repo', default='.')
    w.add_argument('--config', default='.github/medusa-upstream.json')
    w.add_argument('--releases', help='Offline release-list fixture instead of GitHub API')
    w.add_argument('--push', action='store_true')
    n = commands.add_parser('normalize', help='Copy tracked source and rewrite module imports')
    n.add_argument('--source', required=True)
    n.add_argument('--destination', required=True)
    p = commands.add_parser('publish', help='Publish a source SHA already verified by push CI')
    p.add_argument('--repo', default='.')
    p.add_argument('--sha', required=True)
    args = parser.parse_args()
    if args.command == 'watch':
        watch(args)
    elif args.command == 'normalize':
        copy_source(args.source, args.destination)
    else:
        publish(args)


if __name__ == '__main__':
    try:
        main()
    except (ValueError, RuntimeError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
