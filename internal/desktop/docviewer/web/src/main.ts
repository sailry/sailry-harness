import './sailry-theme.css';

import {
  setDefaultFileViewerAssetBaseUrl,
  type FileRenderHandler,
  type FileViewerRenderedInstance,
  type FileViewerRendererPreset,
  type FileViewerThemeMode,
} from '@file-viewer/core';
import { enableFileViewerPdfIdentityFontRepair } from '@file-viewer/capability-pdf-identity-repair';
import { enableFileViewerPptxCharts } from '@file-viewer/capability-pptx-charts';
import { enableFileViewerRtf } from '@file-viewer/capability-rtf';
import officeRenderers from '@file-viewer/preset-office';
import chmRenderer from '@file-viewer/renderer-chm';
import emailRenderer from '@file-viewer/renderer-email';
import ebookRenderer from '@file-viewer/renderer-epub';
import mindmapRenderer from '@file-viewer/renderer-mindmap';
import { mountViewer, type ViewerController, type ViewerMountOptions } from '@file-viewer/web';

type BrowserRendererHandler = FileRenderHandler<FileViewerRenderedInstance, HTMLDivElement>;

// Point all worker/WASM/CMap lookups to our self-hosted loopback bundle using an absolute URL.
const assetBaseUrl = new URL('./file-viewer/', window.location.href).href;
setDefaultFileViewerAssetBaseUrl(assetBaseUrl);

enableFileViewerPdfIdentityFontRepair();
enableFileViewerPptxCharts();
enableFileViewerRtf();

const documentPreset: FileViewerRendererPreset<BrowserRendererHandler> = {
  id: 'sailry-documents',
  label: 'Sailry Document Viewer',
  renderers: [
    ...officeRenderers.renderers,
    ebookRenderer,
    emailRenderer,
    mindmapRenderer,
    chmRenderer,
  ],
};

type SailryThemeTokens = Record<string, string>;

let currentBg = '#ffffff';

function applyThemeTokens(dark: boolean, tokens?: SailryThemeTokens | string | null) {
  const root = document.documentElement;
  root.dataset.sailryDark = dark ? 'true' : 'false';
  root.style.colorScheme = dark ? 'dark' : 'light';

  let parsed: SailryThemeTokens | null = null;
  if (typeof tokens === 'string') {
    const trimmed = tokens.trim();
    if (trimmed.startsWith('{')) {
      try {
        parsed = JSON.parse(trimmed) as SailryThemeTokens;
      } catch {
        parsed = null;
      }
    } else if (trimmed) {
      parsed = { background: trimmed };
    }
  } else if (tokens && typeof tokens === 'object') {
    parsed = tokens;
  }

  const map: Record<string, string> = {
    background: '--sailry-bg',
    foreground: '--sailry-fg',
    secondary: '--sailry-secondary',
    muted: '--sailry-muted',
    muted_foreground: '--sailry-muted-fg',
    accent: '--sailry-accent',
    border: '--sailry-border',
    primary: '--sailry-primary',
    ring: '--sailry-ring',
    radius: '--sailry-radius',
    font_family: '--sailry-font',
  };

  for (const [key, cssVar] of Object.entries(map)) {
    const value = parsed?.[key];
    if (typeof value === 'string' && value.trim()) {
      root.style.setProperty(cssVar, value.trim());
    } else {
      root.style.removeProperty(cssVar);
    }
  }

  currentBg =
    (parsed && typeof parsed.background === 'string' && parsed.background.trim()) ||
    (dark ? '#141414' : '#ffffff');
  root.style.background = currentBg;
  document.body.style.background = currentBg;
}

const params = new URLSearchParams(window.location.search);
const fileUrl = params.get('file') || '';
const fileName = params.get('name') || 'document';
let currentTheme: FileViewerThemeMode = params.get('theme') === 'dark' ? 'dark' : 'light';
let currentLocale = params.get('locale') || 'en';
applyThemeTokens(currentTheme === 'dark', params.get('tokens') || params.get('bg'));

const container = document.getElementById('viewer');
let controller: ViewerController | null = null;

function isSameOriginUrl(raw: string): boolean {
  if (!raw) return false;
  try {
    return new URL(raw, window.location.href).origin === window.location.origin;
  } catch {
    return false;
  }
}

function isPptxFilename(name: string): boolean {
  const lower = name.toLowerCase();
  return (
    lower.endsWith('.pptx') ||
    lower.endsWith('.ppt') ||
    lower.endsWith('.pptm') ||
    lower.endsWith('.ppsx') ||
    lower.endsWith('.potx') ||
    lower.endsWith('.dps') ||
    lower.endsWith('.dpt')
  );
}

function parseRgbBackground(value: string): { r: number; g: number; b: number; a: number } | null {
  const m = value.match(/rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)(?:\s*,\s*([\d.]+))?\s*\)/i);
  if (!m) return null;
  return {
    r: Number(m[1]),
    g: Number(m[2]),
    b: Number(m[3]),
    a: m[4] !== undefined ? Number(m[4]) : 1,
  };
}

function detectPptxSlideTone(slide: HTMLElement): 'authored' | 'light' {
  const bgEl = slide.querySelector<HTMLElement>('.slide-background');
  const slideStyle = getComputedStyle(slide);
  const bgStyle = bgEl ? getComputedStyle(bgEl) : null;

  if (
    (slideStyle.backgroundImage && slideStyle.backgroundImage !== 'none') ||
    (bgStyle && bgStyle.backgroundImage && bgStyle.backgroundImage !== 'none')
  ) {
    return 'authored';
  }

  const bgRgb = bgStyle ? parseRgbBackground(bgStyle.backgroundColor) : null;
  const effective = bgRgb && bgRgb.a > 0.1 ? bgRgb : parseRgbBackground(slideStyle.backgroundColor);
  if (effective && effective.a > 0.1) {
    const lum = (0.2126 * effective.r + 0.7152 * effective.g + 0.0722 * effective.b) / 255;
    return lum < 0.5 ? 'authored' : 'light';
  }
  return 'light';
}

function classifyAllPptxSlides(root: HTMLElement | null, force = false) {
  if (!root || !isPptxFilename(fileName)) return;
  const selector = force
    ? '.flyfish-pptx-content .slide:not(.flyfish-pptx-slide-error)'
    : '.flyfish-pptx-content .slide:not(.flyfish-pptx-slide-error):not([data-sailry-slide-tone])';
  const slides = Array.from(root.querySelectorAll<HTMLElement>(selector));
  if (slides.length === 0) return;
  // Pass 1: batch all computed-style reads before writing attributes to avoid layout thrashing.
  const tones = slides.map((slide) => detectPptxSlideTone(slide));
  // Pass 2: batch all DOM attribute writes.
  for (let i = 0; i < slides.length; i++) {
    slides[i].dataset.sailrySlideTone = tones[i];
  }
}

function buildMountOptions(): ViewerMountOptions {
  return {
    url: fileUrl,
    name: fileName,
    filename: fileName,
    options: {
      preset: documentPreset,
      theme: currentTheme,
      locale: currentLocale,
      styleIsolation: 'none',
      ui: {
        density: 'compact',
        surfaceBackground: currentBg,
      },
      toolbar: false,
      search: false,
      zoomGestures: true,
      text: {
        toolbar: false,
      },
      pdf: {
        toolbar: false,
        zoomToolbar: false,
        navigation: false,
        defaultNavigationVisible: false,
        thumbnails: false,
      },
      presentation: {
        workerUrl: new URL('vendor/pptx/pptx.worker.js', assetBaseUrl).href,
        workerType: 'classic',
      },
    },
  };
}

let slideObserver: MutationObserver | null = null;
let slideClassifyRaf = 0;

if (container && isSameOriginUrl(fileUrl)) {
  if (isPptxFilename(fileName)) {
    slideObserver = new MutationObserver(() => {
      if (slideClassifyRaf) return;
      slideClassifyRaf = window.requestAnimationFrame(() => {
        slideClassifyRaf = 0;
        classifyAllPptxSlides(container, false);
      });
    });
    slideObserver.observe(container, { childList: true, subtree: true });
  }
  controller = mountViewer(container, buildMountOptions());
}

const cleanupViewer = () => {
  if (slideClassifyRaf) {
    window.cancelAnimationFrame(slideClassifyRaf);
    slideClassifyRaf = 0;
  }
  if (slideObserver) {
    slideObserver.disconnect();
    slideObserver = null;
  }
  if (controller) {
    controller.destroy();
    controller = null;
  }
};
window.addEventListener('pagehide', cleanupViewer, { once: true });
window.addEventListener('beforeunload', cleanupViewer, { once: true });

let lastTokensKey = params.get('tokens') || params.get('bg') || '';

function serializeTokensKey(tokens?: SailryThemeTokens | string | null): string {
  if (typeof tokens === 'string') return tokens;
  if (tokens && typeof tokens === 'object') return JSON.stringify(tokens);
  return '';
}

declare global {
  interface Window {
    sailryDocViewer?: {
      setState: (dark: boolean, tokens?: SailryThemeTokens | string, locale?: string) => void;
      setTheme: (dark: boolean, tokens?: SailryThemeTokens | string) => void;
      setLocale: (locale: string) => void;
    };
  }
}

function updateViewerState(dark: boolean, tokens?: SailryThemeTokens | string, locale?: string) {
  const prevTheme = currentTheme;
  const nextTheme: FileViewerThemeMode = dark ? 'dark' : 'light';
  const nextLocale = locale || currentLocale;
  const nextTokensKey = tokens !== undefined ? serializeTokensKey(tokens) : lastTokensKey;
  if (nextTheme === prevTheme && nextLocale === currentLocale && nextTokensKey === lastTokensKey) {
    return;
  }
  currentTheme = nextTheme;
  currentLocale = nextLocale;
  lastTokensKey = nextTokensKey;
  if (tokens !== undefined || nextTheme !== prevTheme) {
    applyThemeTokens(dark, tokens);
  }
  if (controller) {
    void controller
      .update(buildMountOptions())
      .then(() => {
        classifyAllPptxSlides(container, true);
      })
      .catch(() => {});
  } else {
    classifyAllPptxSlides(container, true);
  }
}

window.sailryDocViewer = Object.freeze({
  setState(dark: boolean, tokens?: SailryThemeTokens | string, locale?: string) {
    updateViewerState(dark, tokens, locale);
  },
  setTheme(dark: boolean, tokens?: SailryThemeTokens | string) {
    updateViewerState(dark, tokens, currentLocale);
  },
  setLocale(locale: string) {
    if (!locale) return;
    updateViewerState(currentTheme === 'dark', undefined, locale);
  },
});
