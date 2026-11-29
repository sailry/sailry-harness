# OneWorks portraits

Each Bot portrait is the card the [OneWorks avatar gallery](https://oneworks.cloud/avatar/) shows for a breed: upstream's own snapshot `src/avatarPresetSnapshots/breeds/<species>--<palette>.svg`, with its background, framing, outline and shadow. The presets and display names are in [presets.json](../../internal/portraits/presets.json). Portraits are still; nothing is animated. Desktop cuts each card to a circle when it draws it.

## Reproduce the collection

The cards use SVG filters that MyGo does not render, so a headless Chromium rasterizes them once, offline. Desktop and Mobile embed the same finished PNG files.

```sh
git clone https://github.com/oneworks-ai/avatar.git /tmp/oneworks-avatar
git -C /tmp/oneworks-avatar checkout --detach a06ba84c123cf82e2b1a59c36b403392e22f9d08
python3 -I tools/avatars/export.py /tmp/oneworks-avatar <chromium binary>
```

The exporter checks that the checkout matches the revision in `presets.json`, replaces the `ow-*.png` cards in `apps/mobile/assets/icons/` and draws each card at 512 × 512 in sRGB over a transparent page. It clips the card to its rounded square (34 of its 420 units), as the gallery's tiles do, because a few heads reach past the corner. The 33 cards take about 1.6 MB.

The exporter also generates Flutter’s ordered ID list from the Node manifest and copies the OneWorks license into the package. After changing only the manifest, refresh them from the repository root with `python3 -I tools/avatars/export.py --sync-mobile`. Keep the first `seed_count` entries in their original order to preserve assigned portraits.

[OneWorks license](../../third_party_licenses/oneworks-avatar-MIT.txt).
