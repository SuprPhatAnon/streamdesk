#!/usr/bin/env python3
"""Add the local Streamdesk browser source to the current OBS scene while OBS is closed."""
import copy
import datetime
import json
import os
from pathlib import Path
import shutil
import subprocess
import uuid

root = Path.home() / '.config/obs-studio'
if subprocess.run(['pgrep', '-x', 'obs'], capture_output=True).returncode == 0:
    raise SystemExit('Close OBS before adding the overlay source.')
import configparser
config = configparser.ConfigParser(interpolation=None)
config.read(root / 'user.ini')
collection = config['Basic']['SceneCollectionFile']
if not collection.endswith('.json'):
    collection += '.json'
path = root / 'basic/scenes' / collection
if path.parent != root / 'basic/scenes':
    raise SystemExit('Invalid OBS collection path.')
data = json.loads(path.read_text())
scene = next(s for s in data['sources'] if s.get('id') == 'scene' and s['name'] == data['current_scene'])
name = 'Streamdesk Alerts'
if any(s.get('name') == name for s in data['sources']):
    raise SystemExit('Streamdesk Alerts already exists; no changes made.')
browser = next(s for s in data['sources'] if s.get('id') == 'browser_source')
source = copy.deepcopy(browser)
source.update(name=name, uuid=str(uuid.uuid4()), enabled=True, muted=False, volume=1.0, hotkeys={}, private_settings={})
source['settings'] = {'url': 'http://127.0.0.1:8095/overlay', 'width': 1280, 'height': 720,
                      'reroute_audio': True, 'shutdown': False, 'restart_when_active': False,
                      'webpage_control_level': 0, 'fps': 60, 'fps_custom': True}
item = copy.deepcopy(next(i for i in scene['settings']['items'] if i.get('source_uuid') == browser['uuid']))
item_id = max([scene['settings'].get('id_counter', 0)] + [i.get('id', 0) for i in scene['settings']['items']]) + 1
item.update(name=name, source_uuid=source['uuid'], visible=True, locked=True, id=item_id,
            rot=0.0, pos={'x': 0.0, 'y': 0.0}, pos_rel={'x': -1280/720, 'y': -1.0},
            scale={'x': 1.0, 'y': 1.0}, scale_rel={'x': 1.0, 'y': 1.0},
            scale_ref={'x': 1280.0, 'y': 720.0}, bounds_type=0,
            bounds={'x': 0.0, 'y': 0.0}, bounds_rel={'x': 0.0, 'y': 0.0},
            crop_left=0, crop_right=0, crop_top=0, crop_bottom=0, private_settings={})
scene['settings']['id_counter'] = item_id
scene['settings']['items'].append(item)
data['sources'].append(source)
backup = root / 'settings-backups' / datetime.datetime.now().strftime('streamdesk-%Y%m%d-%H%M%S')
backup.mkdir(parents=True, mode=0o700)
shutil.copy2(path, backup / path.name)
os.chmod(backup / path.name, 0o600)
temp = path.with_suffix('.streamdesk-tmp')
with temp.open('w') as f:
    os.chmod(temp, 0o600)
    json.dump(data, f, indent=4)
os.replace(temp, path)
assert any(s.get('name') == name for s in json.loads(path.read_text())['sources'])
print('Added Streamdesk Alerts at 1280x720 above existing sources in the current scene.')
print('OBS scene backup:', backup)
print('No stream credentials were accessed or changed.')
