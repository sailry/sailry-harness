# OneWorks portraits

The offline exporter uses the OneWorks editor’s named breed resolver, lighting, anatomy, decals and Idle clip. Each portrait uses a fixed seed and a centered, square camera framing. The definition inputs, display names, palette colors and animation settings are in [presets.json](../../internal/portraits/presets.json).

## Reproduce the collection

Use Node 22, npm and the pinned upstream checkout. Playwright installs its matching Chromium headless shell. The browser and its local HTTP server are only used to prepare artwork. The application embeds the finished PNGs.

```sh
git clone https://github.com/oneworks-ai/avatar.git /tmp/oneworks-avatar
git -C /tmp/oneworks-avatar checkout --detach a06ba84c123cf82e2b1a59c36b403392e22f9d08
npm ci --prefix tools/avatars --ignore-scripts --no-audit --no-fund
node tools/avatars/node_modules/playwright/cli.js install chromium --only-shell
node tools/avatars/export.mjs /tmp/oneworks-avatar
go run tools/avatars/compare.go
```

The renderer mounts each captured frame independently. Preview transitions cannot change its sampled pose. Two consecutive exports with Chromium 148.0.7778.96 produced identical SHA-256 checksums for all 66 assets. Each idle sheet is four columns by three rows, sampled from the authored 3,200 ms clip at 128 pixels per cell. Static portraits are 256 × 256. Transparent pixels and a palette alpha channel preserve antialiasing over both window themes. [OneWorks export documentation](https://github.com/oneworks-ai/avatar/tree/a06ba84c123cf82e2b1a59c36b403392e22f9d08/skills/oneworks-avatar).

## Format comparison

The reference PNG from the official renderer is on the left, MyGo’s rendering of its SVG is in the center and the shipped PNG rendered by MyGo is on the right. MyGo reports unsupported SVG filters. Thirty of the 33 SVG exports exceed 30,000 bytes. [Per-preset byte counts](comparison/sizes.json).

![OneWorks reference, MyGo SVG, and MyGo PNG rendering of the red fox](comparison/formats.png)

| Asset | Bytes |
| --- | ---: |
| All 33 candidate SVGs | 1,649,073 |
| All 33 shipped static PNGs | 396,899 |
| All 33 shipped 12-frame PNG sprites | 432,612 |
| Total embedded artwork | 829,511 |

The two single-format screenshots, original fox SVG and original lossless PNG are kept beside the comparison image. These evidence files are outside the embedded directory. [OneWorks license](../../third_party_licenses/oneworks-avatar-MIT.txt).
