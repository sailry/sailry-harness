#!/usr/bin/env python3
"""Rasterize the OneWorks gallery cards that the portrait presets name.

Each preset is OneWorks' own breed snapshot,
src/avatarPresetSnapshots/breeds/<species>--<palette>.svg at the pinned
revision: the card the gallery shows, with its background, framing, outline
and shadow. Chromium draws it at 512 x 512, since the cards use SVG filters
MyGo does not render, clipped to the card's rounded square (34 of its 420
units) as the gallery's tiles clip it: a few heads reach past the corner.

Usage, from the repository root:

    python3 -I tools/avatars/export.py <oneworks checkout> <chromium binary>
"""

import json
import os
import subprocess
import sys
import tempfile

SIZE = 512


def main() -> None:
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    upstream, chromium = sys.argv[1], sys.argv[2]
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    with open(os.path.join(root, "internal/portraits/presets.json"), encoding="utf-8") as f:
        manifest = json.load(f)
    head = subprocess.run(["git", "-C", upstream, "rev-parse", "HEAD"], check=True,
                          capture_output=True, text=True).stdout.strip()
    if head != manifest["upstream"]:
        sys.exit("Check out the OneWorks revision in presets.json: " + manifest["upstream"])
    out = os.path.join(root, "internal/desktop/kit/avatars")
    for name in os.listdir(out):
        if name.endswith(".png"):
            os.remove(os.path.join(out, name))
    snapshots = os.path.join(upstream, "src/avatarPresetSnapshots/breeds")
    with tempfile.TemporaryDirectory() as work:
        for preset in manifest["presets"]:
            source = os.path.join(snapshots, preset["species"] + "--" + preset["palette"] + ".svg")
            page = os.path.join(work, preset["id"] + ".html")
            with open(page, "w", encoding="utf-8") as f:
                f.write('<!doctype html><style>html,body{margin:0;background:transparent}'
                        "img{display:block;width:%dpx;height:%dpx;border-radius:%.4fpx}</style>"
                        '<img src="file://%s">' % (SIZE, SIZE, SIZE * 34 / 420, source))
            subprocess.run([chromium, "--headless=new", "--disable-gpu", "--hide-scrollbars",
                            "--force-device-scale-factor=1", "--force-color-profile=srgb",
                            "--default-background-color=00000000", "--allow-file-access-from-files",
                            "--window-size=%d,%d" % (SIZE, SIZE),
                            "--screenshot=" + os.path.join(out, preset["id"] + ".png"),
                            "file://" + page], check=True, capture_output=True)
            print(preset["id"])


if __name__ == "__main__":
    main()
