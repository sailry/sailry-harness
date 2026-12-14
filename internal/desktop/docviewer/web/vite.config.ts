import { defineConfig, type Plugin } from 'vite';
import { pdfZoomPlugin } from './pdf-zoom.mjs';

function sailrySpreadsheetThemePlugin(): Plugin {
  return {
    name: 'sailry-spreadsheet-theme',
    transform(code, id) {
      if (!id.endsWith('/@file-viewer/renderer-spreadsheet/dist/spreadsheet/view.js')) {
        return null;
      }
      const helper = `
const __sailryToken = (name, fallback) => {
  if (typeof document === 'undefined') return fallback;
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v || fallback;
};
`;
      let out = helper + code;
      const replacements: Array<[string, string]> = [
        [
          `const TABLE_FONT_FAMILY = 'Aptos, Calibri, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif';`,
          `const TABLE_FONT_FAMILY = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Segoe UI", "Helvetica Neue", Arial, sans-serif';`,
        ],
        [
          `backgroundColor: darkMode ? EXCEL_DARK_HEADER_BG : EXCEL_HEADER_BG,`,
          `backgroundColor: __sailryToken('--sailry-surface', darkMode ? '#1b1b1b' : '#f7f7f7'),`,
        ],
        [
          `color: darkMode ? EXCEL_DARK_HEADER_TEXT : EXCEL_HEADER_TEXT,`,
          `color: __sailryToken('--sailry-muted-fg', darkMode ? '#a3a3a3' : '#737373'),`,
        ],
        [
          `backgroundColor: darkMode ? '#18212f' : '#f4f7f9',`,
          `backgroundColor: __sailryToken('--sailry-surface', darkMode ? '#1b1b1b' : '#f7f7f7'),`,
        ],
        [
          `color: darkMode ? '#94a3b8' : '#73808d',`,
          `color: __sailryToken('--sailry-muted-fg', darkMode ? '#a3a3a3' : '#737373'),`,
        ],
        [
          `BORDER_COLOR: darkMode ? EXCEL_DARK_GRID : EXCEL_GRID,`,
          `BORDER_COLOR: __sailryToken('--sailry-grid-border', darkMode ? '#272727' : '#e5e5e5'),`,
        ],
        [
          `HEADER_BG_COLOR: darkMode ? EXCEL_DARK_HEADER_BG : EXCEL_HEADER_BG,`,
          `HEADER_BG_COLOR: __sailryToken('--sailry-surface', darkMode ? '#1b1b1b' : '#f7f7f7'),`,
        ],
        [
          `BODY_BG_COLOR: darkMode ? EXCEL_DARK_BODY_BG : '#ffffff',`,
          `BODY_BG_COLOR: __sailryToken('--sailry-bg', darkMode ? '#141414' : '#ffffff'),`,
        ],
        [
          `HEADER_TEXT_COLOR: darkMode ? EXCEL_DARK_HEADER_TEXT : EXCEL_HEADER_TEXT,`,
          `HEADER_TEXT_COLOR: __sailryToken('--sailry-muted-fg', darkMode ? '#a3a3a3' : '#737373'),`,
        ],
        [
          `BODY_TEXT_COLOR: darkMode ? EXCEL_DARK_BODY_TEXT : '#202124',`,
          `BODY_TEXT_COLOR: __sailryToken('--sailry-fg', darkMode ? '#e5e5e5' : '#171717'),`,
        ],
        [
          `READONLY_COLOR: darkMode ? EXCEL_DARK_BODY_BG : '#ffffff',`,
          `READONLY_COLOR: __sailryToken('--sailry-bg', darkMode ? '#141414' : '#ffffff'),`,
        ],
        [
          `READONLY_TEXT_COLOR: darkMode ? EXCEL_DARK_BODY_TEXT : '#202124',`,
          `READONLY_TEXT_COLOR: __sailryToken('--sailry-fg', darkMode ? '#e5e5e5' : '#171717'),`,
        ],
        [
          `EDIT_BG_COLOR: darkMode ? '#18212f' : '#ffffff',`,
          `EDIT_BG_COLOR: __sailryToken('--sailry-surface', darkMode ? '#1b1b1b' : '#ffffff'),`,
        ],
        [
          `PLACEHOLDER_COLOR: darkMode ? '#94a3b8' : '#8a94a3',`,
          `PLACEHOLDER_COLOR: __sailryToken('--sailry-muted-fg', darkMode ? '#a3a3a3' : '#737373'),`,
        ],
        [
          `SCROLLER_COLOR: darkMode ? '#475569' : '#c1c7d0',`,
          `SCROLLER_TRACK_COLOR: __sailryToken('--sailry-bg', darkMode ? '#141414' : '#ffffff'),\n        SCROLLER_COLOR: __sailryToken('--sailry-scroller', darkMode ? '#3a3a3a' : '#d4d4d4'),`,
        ],
        [
          `SCROLLER_FOCUS_COLOR: darkMode ? '#64748b' : '#9aa0a6',`,
          `SCROLLER_FOCUS_COLOR: __sailryToken('--sailry-scroller-hover', darkMode ? '#525252' : '#a3a3a3'),`,
        ],
        [
          `SELECT_ROW_COL_BG_COLOR: EXCEL_GREEN_SOFT,`,
          `SELECT_ROW_COL_BG_COLOR: darkMode ? 'rgba(255, 255, 255, 0.06)' : 'rgba(0, 0, 0, 0.04)',`,
        ],
        [
          `SELECT_AREA_COLOR: 'rgba(33, 163, 102, 0.14)',`,
          `SELECT_AREA_COLOR: darkMode ? 'rgba(255, 255, 255, 0.09)' : 'rgba(0, 0, 0, 0.07)',`,
        ],
        [
          `SELECT_BORDER_COLOR: EXCEL_GREEN,`,
          `SELECT_BORDER_COLOR: darkMode ? '#737373' : '#525252',`,
        ],
        [
          `AUTOFILL_POINT_BORDER_COLOR: EXCEL_GREEN,`,
          `AUTOFILL_POINT_BORDER_COLOR: darkMode ? '#737373' : '#525252',`,
        ],
      ];
      for (const [target, replacement] of replacements) {
        if (!out.includes(target)) {
          throw new Error(`sailrySpreadsheetThemePlugin: expected snippet not found in spreadsheet/view.js: ${target}`);
        }
        out = out.replace(target, replacement);
      }
      console.log('[sailry-spreadsheet-theme] patched spreadsheet/view.js with live Sailry tokens');
      return { code: out, map: null };
    },
  };
}

function sailryDocxDarkBasePlugin(): Plugin {
  return {
    name: 'sailry-docx-theme',
    transform(code, id) {
      if (!/\/@file-viewer\/docx\/dist\/docx-preview\.m?js$/.test(id)) {
        return null;
      }
      const target = 'const DEFAULT_DARK_MODE_BASE_L = 21.247;';
      if (!code.includes(target)) {
        throw new Error('sailryDocxDarkBasePlugin: expected DEFAULT_DARK_MODE_BASE_L not found in docx-preview.js');
      }
      console.log('[sailry-docx-theme] patched docx-preview.js dark base luminance to match #1a1a1a');
      return {
        code: code.replace(target, 'const DEFAULT_DARK_MODE_BASE_L = 9.26;'),
        map: null,
      };
    },
  };
}

function sailryNeutralizeSlatePlugin(): Plugin {
  const replacements: Array<[RegExp, string]> = [
    [/#(?:0f172a|0f1720|0b1220|111827|111b24|101820|0d1117)\b/gi, '#141414'],
    [/#(?:18212f|1e293b|151f2b|161b22|21262d)\b/gi, '#1c1c1c'],
    [/#334155\b/gi, '#2a2a2a'],
    [/#475569\b/gi, '#525252'],
    [/#(?:e8edf4|edf2f7|eef3f8)\b/gi, '#f5f5f5'],
    [/#172033\b/gi, '#171717'],
    [/rgba\(\s*15\s*,\s*23\s*,\s*42\s*,/gi, 'rgba(20, 20, 20,'],
    [/rgba\(\s*148\s*,\s*163\s*,\s*184\s*,/gi, 'rgba(163, 163, 163,'],
  ];
  return {
    name: 'sailry-neutralize-slate',
    transform(code, id) {
      if (!id.includes('/@file-viewer/')) {
        return null;
      }
      if (!/\.(?:[cm]?js|css)(?:\?.*)?$/.test(id)) {
        return null;
      }
      if (/\/(?:vendor|wasm|worker)\//.test(id)) {
        return null;
      }
      let out = code;
      for (const [pattern, replacement] of replacements) {
        out = out.replace(pattern, replacement);
      }
      if (out === code) {
        return null;
      }
      return { code: out, map: null };
    },
  };
}

export default defineConfig({
  base: './',
  plugins: [pdfZoomPlugin(), sailrySpreadsheetThemePlugin(), sailryDocxDarkBasePlugin(), sailryNeutralizeSlatePlugin()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    target: 'es2022',
  },
});
