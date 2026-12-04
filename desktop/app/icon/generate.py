"""Regenerate the desktop PNGs and macOS icon sets from the shared Stage mark."""

import struct
import subprocess
from pathlib import Path


HERE = Path(__file__).resolve().parent
LOGO = HERE.parents[2] / "apps/web/public/logo.svg"
ENTRIES = (
    ("ic11", 32), ("ic12", 64), ("ic07", 128), ("ic13", 256),
    ("ic08", 256), ("ic14", 512), ("ic09", 512), ("ic10", 1024),
)


def chunk(kind, data):
    return struct.pack(">4sI", kind.encode("ascii"), len(data) + 8) + data


def generate(name, options):
    images = {}
    entries = []
    for kind, size in ENTRIES:
        if size not in images:
            images[size] = subprocess.check_output([
                "rsvg-convert", "-w", str(size), "-h", str(size), *options, LOGO,
            ])
        entries.append(chunk(kind, images[size]))
    (HERE / f"{name}.png").write_bytes(images[1024])
    (HERE / f"{name}.icns").write_bytes(chunk("icns", b"".join(entries)))


if __name__ == "__main__":
    generate("icon", [])
    generate("dev", ["--stylesheet", HERE / "dev.css"])
