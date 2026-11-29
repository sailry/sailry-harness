import { build } from "esbuild";
import { chromium } from "playwright";
import sharp from "sharp";
import { execFileSync } from "node:child_process";
import { mkdtemp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const repository = path.resolve(here, "../..");
const manifest = JSON.parse(
  await readFile(
    path.join(repository, "internal/portraits/presets.json"),
    "utf8",
  ),
);
const upstream = path.resolve(process.argv[2] ?? "oneworks-avatar");
if (
  execFileSync("git", ["-C", upstream, "rev-parse", "HEAD"], {
    encoding: "utf8",
  }).trim() !== manifest.upstream
)
  throw Error("Check out the OneWorks revision in presets.json");
const out = path.join(repository, "internal/desktop/kit/avatars");
const evidence = path.join(here, "comparison");
const bundle = await mkdtemp(path.join(tmpdir(), "oneworks-render-"));
await Promise.all([
  mkdir(out, { recursive: true }),
  mkdir(evidence, { recursive: true }),
]);
let browser, server;
try {
  await build({
    entryPoints: [path.join(here, "render.jsx")],
    outfile: path.join(bundle, "render.js"),
    bundle: true,
    format: "esm",
    platform: "browser",
    alias: { upstream },
    nodePaths: [path.join(here, "node_modules")],
    define: { "process.env.NODE_ENV": '"production"' },
  });
  const html = Buffer.from(
    '<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="/render.css"><div id="root"></div><script type="module" src="/render.js"></script>',
  );
  const assets = {
    "/": ["text/html", html],
    "/render.css": [
      "text/css",
      await readFile(path.join(bundle, "render.css")),
    ],
    "/render.js": [
      "text/javascript",
      await readFile(path.join(bundle, "render.js")),
    ],
  };
  server = createServer((req, res) => {
    const asset = assets[req.url];
    if (!asset) {
      res.writeHead(404).end();
      return;
    }
    res.setHeader("Content-Type", asset[0]);
    res.end(asset[1]);
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  browser = await chromium.launch({ args: ["--force-color-profile=srgb"] });
  const page = await browser.newPage({
    viewport: { width: 800, height: 600 },
    deviceScaleFactor: 1,
    reducedMotion: "reduce",
  });
  await page.goto("http://127.0.0.1:" + server.address().port);
  await page.waitForFunction(() => typeof window.exportPortrait === "function");
  const sizes = [];
  for (const preset of manifest.presets) {
    const result = await page.evaluate(
      (options) => window.exportPortrait(options),
      { preset, frames: manifest.frames, frame_size: manifest.frame_size },
    );
    const raw = Buffer.from(result.png, "base64");
    const svg = Buffer.from(result.svg, "base64");
    const png = await sharp(raw)
      .png({ palette: true, colours: 192, dither: 0, compressionLevel: 9 })
      .toBuffer();
    const tiles = result.motion.map((frame, i) => ({
      input: Buffer.from(frame, "base64"),
      left: (i % 4) * manifest.frame_size,
      top: Math.floor(i / 4) * manifest.frame_size,
    }));
    const sheet = await sharp({
      create: {
        width: 4 * manifest.frame_size,
        height: Math.ceil(manifest.frames / 4) * manifest.frame_size,
        channels: 4,
        background: "#00000000",
      },
    })
      .composite(tiles)
      .png({ palette: true, colours: 128, dither: 0, compressionLevel: 9 })
      .toBuffer();
    await Promise.all([
      writeFile(path.join(out, preset.id + ".png"), png),
      writeFile(path.join(out, preset.id + "-idle.png"), sheet),
    ]);
    if (preset === manifest.presets[0]) {
      await writeFile(path.join(evidence, "fox.svg"), svg);
      await writeFile(path.join(evidence, "oneworks.png"), raw);
    }
    sizes.push({
      id: preset.id,
      svg: svg.length,
      png: png.length,
      sprite: sheet.length,
    });
    console.log(preset.id, png.length, sheet.length, svg.length);
  }
  await writeFile(
    path.join(evidence, "sizes.json"),
    JSON.stringify(sizes, null, 2) + "\n",
  );
} finally {
  if (browser) await browser.close();
  if (server) await new Promise((resolve) => server.close(resolve));
  await rm(bundle, { recursive: true, force: true });
}
