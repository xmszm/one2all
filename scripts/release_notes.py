"""Generate the GitHub Release body for a one2all version from CHANGELOG.md."""
from pathlib import Path
import sys

try:
    sys.stdout.reconfigure(encoding="utf-8")
except Exception:
    pass

root = Path(__file__).resolve().parents[1]
if len(sys.argv) != 2:
    sys.exit('usage: release_notes.py <version>')
version = sys.argv[1].lstrip('v')
tag = 'v' + version
text = (root / 'CHANGELOG.md').read_text(encoding='utf8').replace('\r\n', '\n')
lines = text.splitlines()
title = ''
notes = []
in_section = False
for line in lines:
    if line.startswith('## '):
        if in_section:
            break
        if line == f'## {tag}' or line.startswith(f'## {tag} '):
            in_section = True
            parts = line[3:].split('·', 1)
            title = parts[1].strip() if len(parts) > 1 else ''
        continue
    if in_section:
        notes.append(line)
section = '\n'.join(notes).strip()
if not section:
    sys.exit(f'CHANGELOG.md: missing non-empty section for {tag}')
suffix = f' · {title}' if title else ''
body = (
    f"**[下载 Android ARM64 正式版](https://github.com/xmszm/one2all/releases/download/{tag}/"
    f"io.github.xmszm.one2all-{version}-android-arm64.apk)** · "
    f"[使用指南](https://github.com/xmszm/one2all/blob/{tag}/README.md) · "
    f"[自建 Hub](https://github.com/xmszm/one2all/blob/{tag}/hub/README.md)\n\n"
    f"{section}\n\n"
    f"[协议和测试](https://github.com/xmszm/one2all/blob/{tag}/docs/mesh-preview.md) · "
    f"Android、电脑、Hub、安装脚本统一为 {tag}。"
    f"更新清单由 Ed25519 私钥在 CI 中签名，客户端读取签名清单校验每个安装包；电脑端可执行文件未做系统代码签名。"
)
print(f'one2all {tag}{suffix}')
print('---')
print(body)
