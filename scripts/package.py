"""Build release binaries, pin their hashes in the installers, then build Android."""
from pathlib import Path
import hashlib, json, os, re, shutil, subprocess, sys, tempfile

import quick_install

quick_revision = 'b'
root = Path(__file__).resolve().parents[1]
config = json.loads((root/'app/mygo.json').read_text(encoding='utf8'))
version = config['version']

# Base 100 per field, matching core/version.Number and Android versionCode.
def next_version(value):
    if not re.fullmatch(r'(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)', value):
        raise ValueError('Expected X.Y.Z without leading zeros, Y and Z in 0..99')
    major, minor, patch = map(int, value.split('.'))
    carry, patch = divmod(patch + 1, 100)
    carry, minor = divmod(minor + carry, 100)
    if major + carry > 99999:
        raise ValueError('Release version range exhausted')
    return f'{major + carry}.{minor}.{patch}'

next_version(version)  # Reject non-canonical build and output paths early.
out = root/'dist'/('v'+version)
apk_name = f"{config['android']['identifier']}-{version}-android-arm64.apk"

def digest(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()

def check_version():
    tag = 'v'+version
    # Rebuilding the current tag is allowed locally. New releases must be
    # exactly one step after both published indexes, not a feature-based jump.
    for index in ('nodes.json', 'android-one2all.json'):
        path = root/'updates'/index
        if path.exists():
            current = json.loads(path.read_text(encoding='utf8'))[0]['tag_name']
            if tag != current and tag != 'v'+next_version(current.removeprefix('v')):
                sys.exit(f'{index}: expected v{next_version(current[1:])} after {current}, not {tag}')
    if f'const Tag = "{tag}"' not in (root/'core/version/version.go').read_text(encoding='utf8'):
        sys.exit('core/version and Android versions differ')
    for name in ('install.sh', 'install.ps1', 'install-hub.sh'):
        if not re.search(r"(?m)^\$?version\s*=\s*'?"+re.escape(tag)+r"'?$", (root/'scripts'/name).read_text(encoding='utf8')):
            sys.exit('Installer version mismatch: '+name)

def build_nodes():
    check_version()
    out.mkdir(parents=True, exist_ok=True)
    hashes = {}
    for system in ['windows', 'linux', 'darwin']:
        for arch in ['amd64', 'arm64']:
            for mod in ['node', 'hub']:
                if mod == 'hub' and system == 'darwin':
                    continue
                name = 'one2all' if mod == 'node' else 'one2all-hub'
                target = out/f'{name}-{system}-{arch}'
                if system == 'windows':
                    target = target.with_suffix('.exe')
                print('Building', target.name, flush=True)
                subprocess.run(['go', 'build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', target, '.'],
                               cwd=root/mod, check=True, env={**os.environ, 'GOOS':system, 'GOARCH':arch, 'CGO_ENABLED':'0'})
                hashes[target.name] = digest(target)
    for name in ['install.sh','install.ps1','install-hub.sh']:
        source = (root/'scripts'/name).read_text(encoding='utf8')
        if f'v{version}' not in source:
            sys.exit('Update installer version first: '+name)
        for asset, sha in hashes.items():
            source = source.replace('@'+asset+'@',sha)
        if '@one2all-' in source:
            sys.exit('Missing pinned binary digest')
        (out/name).write_text(source, encoding='utf8',newline='\n')
    pin_installers(out)

def pin_installers(directory):
    # The wrappers embed these two verified Release installers verbatim.
    dest = root/'bootstrap'
    dest.mkdir(exist_ok=True)
    for name in ('install.sh','install.ps1'):
        source = directory/name
        if '@one2all-' in source.read_text(encoding='utf8'):
            sys.exit('Refusing to pin a template')
        shutil.copyfile(source,dest/name)
    print('Commit bootstrap/ before generating the Android release metadata.')

def installer_commit(directory):
    rev = subprocess.check_output(['git','log','-1','--format=%H','--','bootstrap'],cwd=root,text=True).strip()
    if not re.fullmatch(r'[0-9a-f]{40}',rev):
        sys.exit('Missing bootstrap commit')
    for name in ('install.sh','install.ps1'):
        data = subprocess.check_output(['git','show',rev+':bootstrap/'+name],cwd=root)
        if data != (directory/name).read_bytes():
            sys.exit('Bootstrap and Release installers differ; pin and commit both before generating metadata.')
    return rev

def write_metadata(node_version, directory):
    check_version()
    if node_version!=version:
        sys.exit('Publish Android, nodes and Hub together')
    log = (root/'CHANGELOG.md').read_text(encoding='utf8').split('## ',2)[1]
    if not log.startswith('v'+version+' '):
        sys.exit('Update CHANGELOG.md before building')
    for name in ('install.ps1','install.sh'):
        if f'v{node_version}' not in (directory/name).read_text(encoding='utf8'):
            sys.exit('Unexpected installer version')
    commit = installer_commit(directory)
    quick_install.check(quick_revision)
    generated = ('// Code generated by scripts/package.py; DO NOT EDIT.\npackage main\n\n'
                 f'const releaseTag = "v{version}"\n'
                 f'const installerTag = "v{node_version}"\n'
                 f'const installerCommit = "{commit}"\n'
                 f'const quickRevision = "{quick_revision}"\n'
                 f'const psHash = "{digest(directory/"install.ps1")}"\n'
                 f'const shHash = "{digest(directory/"install.sh")}"\n')
    (root/'app/release_gen.go').write_text(generated,encoding='utf8',newline='\n')

def index(preview):
    # Only run *after* the Release and all its assets are public. Do not
    # silently replace metadata for a previously published tag.
    check_version()
    nodes = sorted(p for p in out.glob('one2all-*') if not p.name.startswith('one2all-hub-') and p.is_file())
    if len(nodes) != 6:
        sys.exit('Publish all six desktop platforms before indexing')
    node_item = dict(tag_name='v'+version, draft=False, prerelease=preview,
                     assets=[dict(name=p.name,state='uploaded',size=p.stat().st_size,digest='sha256:'+digest(p)) for p in nodes])
    path = root/'updates/android-one2all.json'
    rows = json.loads(path.read_text(encoding='utf8')) if path.exists() else []
    tag = 'v'+version
    apk = out/apk_name
    notes = (root/'CHANGELOG.md').read_text(encoding='utf8').split('## ',2)[1]
    if not notes.startswith(tag+' '):
        sys.exit('Missing release notes')
    item = dict(tag_name=tag, draft=False, prerelease=preview, body=notes.split('\n',1)[1].strip(),
                assets=[dict(name=apk.name,state='uploaded',size=apk.stat().st_size,digest='sha256:'+digest(apk))])
    for entry in rows:
        if entry['tag_name']==tag:
            if entry!=item:
                sys.exit('This tag is already indexed with different metadata')
            break
    else:
        rows = [item]+rows
    path.parent.mkdir(exist_ok=True)
    (root/'updates/nodes.json').write_text(json.dumps([node_item],indent=2)+'\n',encoding='utf8',newline='\n')
    path.write_text(json.dumps(rows,indent=2,ensure_ascii=False)+'\n',encoding='utf8',newline='\n')

    # Publish only public, verified metadata to the Pages subtree, not binaries.
    public = root/'pages/updates'
    public.mkdir(parents=True, exist_ok=True)
    for file in (path, root/'updates/nodes.json'):
        shutil.copyfile(file,public/file.name)

def signed_android():
    check_version()
    generated = (root/'app/release_gen.go').read_text(encoding='utf8')
    for field in ('releaseTag','installerTag'):
        if f'const {field} = "v{version}"' not in generated:
            sys.exit('Regenerate matching Android metadata first')
    for name in ('install.sh','install.ps1','install-hub.sh'):
        if not (out/name).is_file() or (name!='install-hub.sh' and digest(out/name) not in generated):
            sys.exit('Missing or stale installer: '+name)
    quick_install.check(quick_revision)
    # Stage only source files. Never write a local key path to tracked mygo.json.
    keystore = os.getenv('ONE2ALL_KEYSTORE')
    if not keystore or not Path(keystore).is_file() or not os.getenv('MYGO_ANDROID_KEYSTORE_PASSWORD'):
        sys.exit('android-release requires ONE2ALL_KEYSTORE and MYGO_ANDROID_KEYSTORE_PASSWORD')
    if (out/apk_name).exists():
        sys.exit('Refusing to overwrite an existing release APK')
    with tempfile.TemporaryDirectory(prefix='o2a-release-') as tmp:
        for name in ('app','core'):
            shutil.copytree(root/name, Path(tmp)/name, ignore=shutil.ignore_patterns(
                '.mygo', '.agents', 'build', '*.p12', '*.jks', '*.keystore', '.env*'))
        app = Path(tmp)/'app'
        settings = json.loads((app/'mygo.json').read_text(encoding='utf8'))
        settings['android'].update(keystore=str(Path(keystore).resolve()), keyAlias='one2all')
        (app/'mygo.json').write_text(json.dumps(settings), encoding='utf8')
        android(app, out)

def android(app, destination):
    # MyGo generates the default launcher layers. Add our night-qualified
    # resource to the Android host's standard main source set before Gradle.
    shutil.copytree(app/'android-res',app/'.mygo/android/app/src/main/res',dirs_exist_ok=True)
    subprocess.run(['go','tool','mygo','build','-platform','android/arm64'],cwd=app,check=True)
    destination.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(app/f'build/android/one2all-{version}.apk',destination/apk_name)
    subprocess.run([sys.executable,root/'scripts/notices.py',destination/'THIRD_PARTY_NOTICES.txt',app],check=True)
    lines = [f'{digest(p)}  {p.name}\n' for p in sorted(destination.iterdir()) if p.name!='SHA256SUMS.txt' and p.is_file()]
    (destination/'SHA256SUMS.txt').write_text(''.join(lines),encoding='ascii',newline='\n')

if __name__ == '__main__':
    if sys.argv[1:] == ['next']:
        print('v'+next_version(version))
    elif sys.argv[1:] == ['nodes']:
        build_nodes()
    elif len(sys.argv)==3 and sys.argv[1]=='pin-installers' and re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+',sys.argv[2]):
        pin_installers(root/'dist'/sys.argv[2])
    elif len(sys.argv)==3 and sys.argv[1]=='android-metadata' and re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+',sys.argv[2]):
        write_metadata(sys.argv[2][1:], root/'dist'/sys.argv[2])
    elif sys.argv[1:] == ['android']:
        android(root/'app', root/'dist'/'local'/('v'+version))
    elif sys.argv[1:] == ['android-release']:
        signed_android()
    elif sys.argv[1:] in (['index','preview'],['index','stable']):
        index(sys.argv[2]=='preview')
    else:
        sys.exit('Usage: python scripts/package.py next | nodes | pin-installers vX.Y.Z | android-metadata vX.Y.Z | android | android-release | index preview | index stable')
