"""Produce an isolated Android preview and host binary. No publishing or install."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import sys
import hashlib

root = Path(__file__).resolve().parents[1]
output = root / 'dist' / 'mesh-preview'
output.mkdir(parents=True, exist_ok=True)


def stage(folder):
    app = folder / 'app'
    ignore = shutil.ignore_patterns('.mygo', '.agents', 'build', '*_test.go')
    for name in ('app', 'core'):
        shutil.copytree(root / name, folder / name, ignore=ignore)
    config = app / 'mygo.json'
    settings = json.loads(config.read_text(encoding='utf8'))
    settings['name'] = 'one2all P2P'
    settings['android']['identifier'] = 'io.github.xmszm.one2all.meshpreview'
    config.write_text(json.dumps(settings), encoding='utf8')
    shutil.copytree(app / 'android-res', app / '.mygo/android/app/src/main/res')
    return app


if __name__ == '__main__':
    suffix = '.exe' if os.name == 'nt' else ''
    assets = []
    for module, name in [('node','one2all'),('hub','one2all-hub')]:
        target = output / (name + suffix)
        subprocess.run(['go','build','-trimpath','-ldflags=-s -w','-o',target,'.'],cwd=root/module,check=True)
        assets.append(target)
    with tempfile.TemporaryDirectory(prefix='o2amesh-') as tmp:
        app = stage(Path(tmp))
        subprocess.run(['go','tool','mygo','build','-platform','android/arm64'],cwd=app,check=True)
        apk, = (app/'build/android').glob('*.apk')
        shutil.copyfile(apk, output/'one2all-p2p-arm64.apk')
        # Notices come from the Android build's SDK inventory and Go module graph.
        subprocess.run([sys.executable,root/'scripts/notices.py',output/'THIRD_PARTY_NOTICES.txt',app],check=True)
    assets += [output/'one2all-p2p-arm64.apk',output/'THIRD_PARTY_NOTICES.txt']
    (output/'SHA256SUMS.txt').write_text(''.join(
        f'{hashlib.sha256(f.read_bytes()).hexdigest()}  {f.name}\n' for f in assets
    ),encoding='ascii',newline='\n')
