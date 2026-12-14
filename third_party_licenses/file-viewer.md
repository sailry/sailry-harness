# Embedded Document Viewer (`flyfish-dev/file-viewer`)

Desktop's offline rich-document previewer (`internal/desktop/docviewer/bundle.zip`)
bundles `flyfish-dev/file-viewer` (`@file-viewer/*` v3.3.7, Apache-2.0,
https://github.com/flyfish-dev/file-viewer) and its bundled renderer assets.

## Build-Time Modifications (Apache-2.0 §4(b))

The Vite build pipeline in `internal/desktop/docviewer/web/vite.config.ts` applies
the following build-time patches when assembling `bundle.zip`:

- `@file-viewer/renderer-pdf/dist/vendor/pdfjs/legacy/web/pdf_viewer.mjs`:
  `web/pdf-zoom.mjs` preserves the last visible same-page canvas during an
  interrupted zoom, limits offscreen canvases and ignores callbacks from
  superseded render tasks.
- `@file-viewer/renderer-pdf/dist/pdf.js`: cancels workers that finish
  initializing after their document closes.
- `@file-viewer/renderer-spreadsheet/dist/spreadsheet/view.js`: reads Sailry's
  live CSS palette tokens (`--sailry-bg`, `--sailry-surface`, `--sailry-grid-border`,
  `--sailry-fg`, `--sailry-muted-fg`, `--sailry-scroller`) and neutral scrollbar
  track/selection colors.
- `@file-viewer/docx/dist/docx-preview.mjs`: calibrates `DEFAULT_DARK_MODE_BASE_L`
  from `21.247` to `9.26` so dark-mode DOCX pages match PDF's `#1a1a1a` surface.
- `@file-viewer/*` renderer JS/CSS modules: maps hardcoded slate-blue UI chrome
  colors to Sailry's neutral gray palette.

## Licenses

- `@file-viewer/*`: Apache-2.0 — retained in `file-viewer-Apache-2.0.txt`.
- `@fontsource-variable/noto-sans-sc` (PDF CJK fallback fonts bundled under
  `file-viewer/vendor/pdf/fonts/`): SIL Open Font License 1.1 — retained in
  `noto-sans-sc-OFL-1.1.txt`.
- Transitive vendor licenses (including MPL-2.0, MIT, BSD, ISC, Zlib, BSL-1.0)
  are retained inside `internal/desktop/docviewer/bundle.zip` and pinned in
  `internal/desktop/docviewer/web/package-lock.json`.
