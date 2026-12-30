"""Regenerate the desktop PNGs and macOS icon sets.

Stage: the shared mark (apps/web/public/logo.svg) through rsvg-convert.
Stage Dev: the server's own renderer (server/internal/appicon), so the
packaged icon matches a development server's default (Lemon tile, DEV badge).
"""

import struct
import subprocess
import tempfile
from pathlib import Path


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
LOGO = ROOT / "apps/web/public/logo.svg"
SERVER = ROOT / "server"
ENTRIES = (
    ("ic11", 32), ("ic12", 64), ("ic07", 128), ("ic13", 256),
    ("ic08", 256), ("ic14", 512), ("ic09", 512), ("ic10", 1024),
)


def chunk(kind, data):
    return struct.pack(">4sI", kind.encode("ascii"), len(data) + 8) + data


def generate(name, render):
    images = {}
    entries = []
    for kind, size in ENTRIES:
        if size not in images:
            images[size] = render(size)
        entries.append(chunk(kind, images[size]))
    (HERE / f"{name}.png").write_bytes(images[1024])
    (HERE / f"{name}.icns").write_bytes(chunk("icns", b"".join(entries)))


def logo(size):
    return subprocess.check_output(["rsvg-convert", "-w", str(size), "-h", str(size), LOGO])


if __name__ == "__main__":
    generate("icon", logo)
    with tempfile.TemporaryDirectory() as tmp:
        tool = Path(tmp) / "appicon-png"
        subprocess.check_call(["go", "build", "-o", tool, "./internal/appicon/cmd/appicon-png"], cwd=SERVER)
        generate("dev", lambda size: subprocess.check_output([tool, "-size", str(size), "-dev"]))
