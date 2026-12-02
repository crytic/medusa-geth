#!/usr/bin/env python3
"""Run in a disposable Medusa checkout; uses a normalized local geth module.

Intentionally updates this checkout's go.mod/go.sum for the candidate graph.
Never run against a developer's dirty checkout. Tests use no Go workspace and
write provenance plus uncached test events for upload/review.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--geth', required=True)
parser.add_argument('--source', required=True, help='Original candidate checkout, for SHA provenance')
args = parser.parse_args()
geth = Path(args.geth).resolve()
if subprocess.check_output(['git', 'status', '--porcelain'], text=True).strip():
    sys.exit('Use a clean, disposable Medusa checkout')
env = dict(os.environ, GOWORK='off', GOFLAGS='')
# The logging suite checks its own color setting; host NO_COLOR overrides it.
env.pop('NO_COLOR', None)
with open('medusa-test-evidence.txt', 'w') as evidence:
    evidence.write('GOWORK=off\nGOFLAGS=\nNO_COLOR=unset\n')
    for command in (['git', '-C', str(Path(args.source).resolve()), 'rev-parse', 'HEAD'], ['git', 'rev-parse', 'HEAD'], ['go', 'version'], ['solc', '--version']):
        evidence.write(' '.join(command) + '\n')
        evidence.write(subprocess.check_output(command, env=env, text=True))
    subprocess.run(['go', 'mod', 'edit', f'-replace=github.com/crytic/medusa-geth={geth}'], env=env, check=True)
    subprocess.run(['go', 'mod', 'tidy'], env=env, check=True)
    resolved = subprocess.check_output(['go', 'list', '-m', '-json', 'github.com/crytic/medusa-geth'], env=env, text=True)
    evidence.write(resolved)
    module = json.loads(resolved)
    if Path(module['Replace']['Dir']).resolve() != geth:
        sys.exit('Medusa is not using the requested local geth candidate')
subprocess.run(['go', 'build', './...'], env=env, check=True)
# Stream and retain test events. Preserve test failures through log capture.
with open('medusa-test-results.jsonl', 'w') as output:
    process = subprocess.Popen(['go', 'test', '-count=1', '-timeout=30m', '-p', '2', '-json', './...'], env=env,
                               stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    for line in process.stdout:
        output.write(line)
        print(line, end='')
    result = process.wait()
sys.exit(result)
