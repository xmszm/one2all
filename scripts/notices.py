"""Collect notices for the libraries included in one2all release builds."""
import os, re, subprocess, sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
modules = {}
lab = sys.argv[3:] == ['--lab']
projects = [('app',['android']), ('node',['windows','linux','darwin']), ('hub',['windows','linux'])]
if lab:
    projects = [('lab',['android']), ('lab/cmd/one2all-lab',['windows','linux','darwin'])]
for project, systems in projects:
    for system in systems:
        for arch in (['arm64'] if system=='android' else ['amd64','arm64']):
            data = subprocess.check_output(['go','list','-deps','-f','{{if .Module}}{{.Module.Path}} {{.Module.Version}}|{{.Module.Dir}}{{end}}','.'],
                cwd=root/project, env={**os.environ,'GOOS':system,'GOARCH':arch,'CGO_ENABLED':'1' if system=='android' else '0'},text=True)
            for pair in data.splitlines():
                if '|' in pair:
                    key,directory = pair.split('|',1)
                    if key.split()[0] not in ['app','one2all/core','one2all/hub','one2all/node','one2all/lab']:
                        modules[key] = Path(directory)
modules['Go runtime and standard library'] = Path(subprocess.check_output(['go','env','GOROOT'],text=True).strip())
with Path(sys.argv[1]).open('w', encoding='utf8',newline='\n') as f:
    print((root/'LICENSE').read_text(encoding='utf8'),file=f)
    apache = 'github.com/ebitengine/purego' if lab else 'charm.land/cvt'
    print(f'Android libraries (Apache License 2.0; see full text under {apache}):',file=f)
    app = Path(sys.argv[2]) if len(sys.argv) > 2 else root/'app'
    data = (app/'.mygo/android/app/build/outputs/sdk-dependencies/release/sdkDependencies.txt').read_text(encoding='utf8')
    for lib in sorted(re.findall(r'groupId: "(.*?)"\s+artifactId: "(.*?)"\s+version: "(.*?)"', data)):
        print(':'.join(lib),file=f)
    for name,folder in sorted(modules.items()):
        files = sorted(p for p in folder.iterdir() if p.is_file() and p.name.lower().startswith(('license','notice','copying','copyright')))
        if not files:
            sys.exit('Missing license for '+name)
        for file in files:
            print('\n'+'='*72+'\n'+name+' / '+file.name+'\n',file=f)
            print(file.read_text(encoding='utf8'),file=f)
