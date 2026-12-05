#!/usr/bin/env python3
"""Configure a new dashboard password without displaying it or exporting one."""
import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('--cluster', action='store_true', help='configure phat-cluster/streamdesk')
parser.add_argument('--binary', default='./bin/streamdesk')
parser.add_argument('--data', default='data', help='private local directory for the new login')
args = parser.parse_args()
directory = Path(args.data).resolve()
directory.mkdir(mode=0o700, parents=True, exist_ok=True)
directory.chmod(0o700)
password = secrets.token_urlsafe(36)
command = ([
    'kubectl', '--context', 'phat-cluster', '-n', 'streamdesk', 'exec', '-i',
    'deployment/streamdesk', '-c', 'streamdesk', '--', '/streamdesk',
    '-data=/state/data', '-set-admin-password',
] if args.cluster else [args.binary, '-data=' + str(directory), '-set-admin-password'])
try:
    subprocess.run(command, input=password, text=True, check=True, capture_output=True)
except subprocess.CalledProcessError:
    raise SystemExit('Password setup failed; no credentials were displayed.')
fd, temporary = tempfile.mkstemp(prefix='.dashboard-login-', dir=directory)
try:
    with os.fdopen(fd, 'w') as out:
        json.dump({'username': 'bryan', 'password': password}, out)
        out.flush()
        os.fsync(out.fileno())
    os.replace(temporary, directory / 'dashboard-login.json')
finally:
    if os.path.exists(temporary):
        os.unlink(temporary)
print('New dashboard login saved privately in ' + str(directory / 'dashboard-login.json'))
print('Restart Streamdesk to activate it. The server stores only a salted password hash.')
