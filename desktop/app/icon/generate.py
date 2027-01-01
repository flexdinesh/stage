"""Regenerate the desktop icons and the website's favicon.ico.

Every icon is drawn by the server's own renderer (server/internal/appicon),
so the packaged icons match what a server serves: Stage's ink tile, and the
orange DEV tile of a development server. The PNGs (Linux) are rounded tiles.
The ICNS sets are cut to the macOS tile here (desktop/app/icontile): macOS 26
leaves that shape as it is, and older versions draw an icon unmasked.
"""

import struct
import subprocess
import tempfile
from pathlib import Path


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
WEBSITE_ICO = ROOT / "apps/website/public/favicon.ico"
ENTRIES = (
    ("ic11", 32), ("ic12", 64), ("ic07", 128), ("ic13", 256),
    ("ic08", 256), ("ic14", 512), ("ic09", 512), ("ic10", 1024),
)


def chunk(kind, data):
    return struct.pack(">4sI", kind.encode("ascii"), len(data) + 8) + data


def write_icns(name, render):
    images = {}
    entries = []
    for kind, size in ENTRIES:
        if size not in images:
            images[size] = render(size)
        entries.append(chunk(kind, images[size]))
    (HERE / f"{name}.icns").write_bytes(chunk("icns", b"".join(entries)))


def output(tool, *args, **kwargs):
    return subprocess.check_output([tool, *map(str, args)], **kwargs)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        draw, tile = Path(tmp) / "appicon-png", Path(tmp) / "icontile"
        subprocess.check_call(["go", "build", "-o", draw, "./internal/appicon/cmd/appicon-png"], cwd=ROOT / "server")
        subprocess.check_call(["go", "build", "-o", tile, "./icontile/cmd/icontile"], cwd=ROOT / "desktop/app")

        def macos(size, *flags):
            side = int(output(tile, "-size", size, "-side"))
            return output(tile, "-size", size, input=output(draw, "-size", side, *flags))

        for name, flags in (("icon", ()), ("dev", ("-dev",))):
            (HERE / f"{name}.png").write_bytes(output(draw, "-size", 1024, "-shape", "rounded", *flags))
            write_icns(name, lambda size: macos(size, *flags))
        WEBSITE_ICO.write_bytes(output(draw, "-shape", "ico"))
