#!/usr/bin/env python3
"""Offline checks for release selection, mirror guards and module normalization."""
import importlib.util
import pathlib
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest

sys.dont_write_bytecode = True

HELPER = pathlib.Path(__file__).with_name('medusa-upstream.py')


class AutomationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not HELPER.is_file():
            return
        spec = importlib.util.spec_from_file_location('upstream', HELPER)
        cls.api = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.api)

    def setUp(self):
        self.assertTrue(HELPER.is_file(), 'release automation helper does not exist yet')

    def test_releases_are_ordered_without_prereleases_or_downgrades(self):
        releases = [
            {'tag_name': 'v1.18.0'}, {'tag_name': 'v1.17.12'},
            {'tag_name': 'v1.17.11'}, {'tag_name': 'v1.16.99'},
            {'tag_name': 'v1.17.13', 'draft': True},
            {'tag_name': 'v1.17.14', 'prerelease': True},
            {'tag_name': 'v1.19.0-rc1'}, {'tag_name': 'main'},
        ]
        self.assertEqual(self.api.release_tags(releases, 'v1.17.10'),
                         ['v1.17.11', 'v1.17.12', 'v1.18.0'])

    def test_rejects_untrusted_tag_and_config_sha(self):
        for value in ['--upload-pack=bad', 'v1.17.0;bad', 'v1.17.0-rc1']:
            with self.assertRaises(ValueError):
                self.api.version(value)
        with self.assertRaises(ValueError):
            self.api.validate_sha('main')

    def test_normalization_changes_imports_but_preserves_automation_and_binaries(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp)
            (repo / 'sample.go').write_text('import "github.com/ethereum/go-ethereum/core/vm"\n')
            (repo / 'go.mod').write_text('module github.com/ethereum/go-ethereum\n')
            (repo / 'binary').write_bytes(b'\xffgithub.com/ethereum/go-ethereum')
            (repo / 'scripts').mkdir()
            control = repo / 'scripts/medusa-upstream.py'
            control.write_text('UPSTREAM = "github.com/ethereum/go-ethereum"\n')
            (repo / 'docs').mkdir()
            guide = repo / 'docs/medusa-upstream-plan.md'
            guide.write_text('https://github.com/ethereum/go-ethereum/releases\n')
            self.api.normalize(repo)
            self.assertEqual(guide.read_text(), 'https://github.com/ethereum/go-ethereum/releases\n')
            self.assertIn('github.com/crytic/medusa-geth/core/vm', (repo / 'sample.go').read_text())
            self.assertEqual((repo / 'go.mod').read_text(), 'module github.com/crytic/medusa-geth\n')
            self.assertEqual((repo / 'binary').read_bytes(), b'\xffgithub.com/ethereum/go-ethereum')
            self.assertIn('github.com/ethereum/go-ethereum', control.read_text())
            before = (repo / 'sample.go').read_bytes()
            self.api.normalize(repo)
            self.assertEqual(before, (repo / 'sample.go').read_bytes())

    def test_mirror_must_be_consumed_before_advancing(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp)
            def git(*args):
                return subprocess.check_output(['git', '-C', str(repo), *args], text=True).strip()
            git('init', '-q')
            git('config', 'user.email', 'test@example.invalid')
            git('config', 'user.name', 'Test')
            git('commit', '--allow-empty', '-qm', 'base')
            base = git('rev-parse', 'HEAD')
            git('commit', '--allow-empty', '-qm', 'next')
            next_sha = git('rev-parse', 'HEAD')
            self.api.require_consumed(repo, next_sha, base)
            with self.assertRaises(ValueError):
                self.api.require_consumed(repo, base, next_sha)


    def test_copy_preserves_dangling_symlinks_and_excludes_untracked_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp) / 'source'
            repo.mkdir()
            subprocess.run(['git', 'init', '-q', str(repo)], check=True)
            (repo / 'go.mod').write_text('module github.com/ethereum/go-ethereum\n')
            (repo / 'fixture').symlink_to('missing-submodule/fixture')
            (repo / 'existing').mkdir()
            (repo / 'directory-link').symlink_to('existing', target_is_directory=True)
            subprocess.run(['git', '-C', str(repo), 'add', 'go.mod', 'fixture', 'directory-link'], check=True)
            (repo / 'untracked-secret').write_text('not part of the candidate')
            dest = pathlib.Path(tmp) / 'normalized'
            self.api.copy_source(repo, dest)
            self.assertTrue((dest / 'fixture').is_symlink())
            self.assertTrue((dest / 'directory-link').is_symlink())
            self.assertFalse((dest / 'untracked-secret').exists())
            with self.assertRaises(ValueError):
                self.api.copy_source(repo, repo / 'nested')

    def test_publication_preserves_consumer_history_and_rejects_stale_source(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp) / 'checkout'
            remote = pathlib.Path(tmp) / 'origin.git'
            subprocess.run(['git', 'init', '--bare', '-q', str(remote)], check=True)
            subprocess.run(['git', 'init', '-q', str(repo)], check=True)
            def git(*args):
                return subprocess.check_output(['git', '-C', str(repo), *args], text=True).strip()
            git('config', 'user.name', 'Test')
            git('config', 'user.email', 'test@example.invalid')
            git('remote', 'add', 'origin', str(remote))
            (repo / 'scripts').mkdir()
            (repo / 'scripts/medusa-upstream.py').write_bytes(HELPER.read_bytes())
            (repo / 'go.mod').write_text('module github.com/ethereum/go-ethereum\n')
            (repo / 'sample.go').write_text('import "github.com/ethereum/go-ethereum/core/vm"\n')
            git('add', '.')
            git('commit', '-qm', 'source')
            source = git('rev-parse', 'HEAD')
            git('branch', 'geth-source')
            git('checkout', '-qb', 'eth-latest')
            self.api.normalize(repo)
            git('add', '.')
            git('commit', '-qm', 'old publication')
            previous = git('rev-parse', 'HEAD')
            git('push', '-q', 'origin', 'geth-source', 'eth-latest')
            git('checkout', 'geth-source')
            (repo / 'new.go').write_text('package newcode\n')
            git('add', '.')
            git('commit', '-qm', 'new source')
            current = git('rev-parse', 'HEAD')
            git('push', '-q', 'origin', 'geth-source')
            with self.assertRaises(ValueError):
                self.api.publish(SimpleNamespace(repo=repo, sha=source))
            self.assertEqual(git('rev-parse', 'refs/remotes/origin/eth-latest'), previous)
            self.api.publish(SimpleNamespace(repo=repo, sha=current))
            published = git('rev-parse', 'refs/remotes/origin/eth-latest')
            self.assertEqual(git('rev-parse', published + '^'), previous)
            self.assertEqual(git('show', published + ':go.mod'), 'module github.com/crytic/medusa-geth')
            self.assertIn('github.com/crytic/medusa-geth/core/vm', git('show', published + ':sample.go'))
            self.assertEqual(git('show', published + ':new.go'), 'package newcode')
            git('checkout', 'geth-source')
            (repo / 'scripts/medusa-upstream.py').write_text('# different normalizer\n')
            git('add', '.')
            git('commit', '-qm', 'helper drift')
            git('push', '-q', 'origin', 'geth-source')
            with self.assertRaisesRegex(ValueError, 'helpers differ'):
                self.api.publish(SimpleNamespace(repo=repo, sha=git('rev-parse', 'HEAD')))
            self.assertEqual(git('rev-parse', 'refs/remotes/origin/eth-latest'), published)

    def test_newer_integrated_release_skips_divergent_old_maintenance_release(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp)
            def git(*args):
                return subprocess.check_output(['git', '-C', str(repo), *args], text=True).strip()
            git('init', '-q')
            git('config', 'user.email', 'test@example.invalid')
            git('config', 'user.name', 'Test')
            git('commit', '--allow-empty', '-qm', 'baseline')
            baseline = git('rev-parse', 'HEAD')
            git('commit', '--allow-empty', '-qm', '1.18.0')
            integrated = git('rev-parse', 'HEAD')
            git('commit', '--allow-empty', '-qm', '1.18.1')
            future = git('rev-parse', 'HEAD')
            git('checkout', '-qb', 'maintenance', baseline)
            git('commit', '--allow-empty', '-qm', '1.17.12')
            maintenance = git('rev-parse', 'HEAD')
            releases = [('v1.17.12', maintenance), ('v1.18.0', integrated), ('v1.18.1', future)]
            self.assertEqual(self.api.select_candidate(repo, releases, 'v1.17.10', integrated),
                             ('v1.18.1', future))

    def test_mirror_rollover_requires_consumption_and_rejects_concurrent_update(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = pathlib.Path(tmp) / 'checkout'
            remote = pathlib.Path(tmp) / 'origin.git'
            subprocess.run(['git', 'init', '--bare', '-q', str(remote)], check=True)
            subprocess.run(['git', 'init', '-q', str(repo)], check=True)
            def git(*args):
                return subprocess.check_output(['git', '-C', str(repo), *args], text=True).strip()
            git('config', 'user.name', 'Test')
            git('config', 'user.email', 'test@example.invalid')
            git('remote', 'add', 'origin', str(remote))
            git('commit', '--allow-empty', '-qm', 'shared baseline')
            baseline = git('rev-parse', 'HEAD')
            git('commit', '--allow-empty', '-qm', 'old maintenance release')
            old = git('rev-parse', 'HEAD')
            git('branch', 'geth-source')
            git('checkout', '-qb', 'next-release', baseline)
            git('commit', '--allow-empty', '-qm', 'new release line')
            new = git('rev-parse', 'HEAD')
            self.api.push_mirror(repo, old, None, old)
            with self.assertRaises(ValueError):
                self.api.push_mirror(repo, baseline, old, new)
            self.assertEqual(git('ls-remote', 'origin', 'refs/heads/upstream-release').split()[0], old)
            self.api.push_mirror(repo, old, old, new)
            self.assertEqual(git('ls-remote', 'origin', 'refs/heads/upstream-release').split()[0], new)
            self.assertEqual(git('rev-parse', 'geth-source'), old)
            git('checkout', '-q', 'geth-source')
            git('merge', '--no-ff', '-m', 'integrate new release', new)
            source = git('rev-parse', 'HEAD')
            git('checkout', '-q', 'next-release')
            git('commit', '--allow-empty', '-qm', 'following release')
            next_release = git('rev-parse', 'HEAD')
            # Another publisher changes the mirror after this watcher read it.
            git('push', '-q', '--force', 'origin', f'{old}:refs/heads/upstream-release')
            with self.assertRaises(subprocess.CalledProcessError):
                self.api.push_mirror(repo, source, new, next_release)
            self.assertEqual(git('ls-remote', 'origin', 'refs/heads/upstream-release').split()[0], old)

if __name__ == '__main__':
    unittest.main()
