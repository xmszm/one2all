"""Build isolated, development-only lab tools without touching release assets."""
from pathlib import Path
import hashlib
import json
import os
import shutil
import subprocess
import sys

root = Path(__file__).resolve().parents[1]
lab = root / 'lab'
output = root / 'dist/mesh-lab'
output.mkdir(parents=True, exist_ok=True)
config = json.loads((lab / 'mygo.json').read_text(encoding='utf8'))
if config['android']['identifier'] != 'io.github.xmszm.one2all.lab':
    sys.exit('Refusing to build a non-lab package')
cli = output / ('one2all-lab.exe' if os.name == 'nt' else 'one2all-lab')
subprocess.run(['go','build','-trimpath','-ldflags=-s -w','-o',cli,'./cmd/one2all-lab'],cwd=lab,check=True)
subprocess.run(['go','tool','mygo','build','-platform','android/arm64'],cwd=lab,check=True)
apk = output / 'one2all-lab-arm64.apk'
shutil.copyfile(lab/'build/android'/f"one2all-lab-{config['version']}.apk",apk)
notices = output / 'THIRD_PARTY_NOTICES.txt'
subprocess.run([sys.executable,root/'scripts/notices.py',notices,lab,'--lab'],check=True)
(output/'SHA256SUMS.txt').write_text(''.join(f'{hashlib.sha256(f.read_bytes()).hexdigest()}  {f.name}\n'
                                         for f in [cli,apk,notices]),encoding='ascii',newline='\n')
