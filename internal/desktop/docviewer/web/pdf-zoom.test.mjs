import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { pdfZoomPlugin } from './pdf-zoom.mjs';

// Run the bundled PDFPageView's actual update, draw and reset paths. Only the
// DOM and the PDF page's asynchronous rasterizer are simulated.
class Element {
  style = { setProperty() {} };
  classList = { add() {}, remove() {} };
  childNodes = [];
  parentNode = null;
  setAttribute() {}
  removeAttribute() {}
  prepend(node) {
    node.parentNode = this;
    this.childNodes.unshift(node);
  }
  remove() {
    if (!this.parentNode) return;
    const siblings = this.parentNode.childNodes;
    siblings.splice(siblings.indexOf(this), 1);
    this.parentNode = null;
  }
  replaceWith(node) {
    const siblings = this.parentNode.childNodes;
    siblings[siblings.indexOf(this)] = node;
    node.parentNode = this.parentNode;
    this.parentNode = null;
  }
}

globalThis.window = globalThis;
globalThis.screen = { availWidth: 1200, availHeight: 800 };
globalThis.document = { documentElement: new Element(), createElement: () => new Element() };
globalThis.requestAnimationFrame = () => 0;
globalThis.DOMMatrix = class {};
const legacy = new URL('dist/vendor/pdfjs/legacy/', import.meta.resolve('@file-viewer/renderer-pdf/package.json'));
const viewer = new URL('web/pdf_viewer.mjs', legacy);
globalThis.pdfjsLib = await import(new URL('build/pdf.mjs', legacy));
const { RenderingCancelledException } = pdfjsLib;
const plugin = pdfZoomPlugin();
const { code } = plugin.transform(await readFile(viewer, 'utf8'), viewer.pathname);
const { PDFPageView, EventBus, RenderingStates } = await import(`data:text/javascript;base64,${Buffer.from(code + '\n//# sourceURL=pdf_viewer.mjs').toString('base64')}`);

function viewport({ scale, rotation = 0 }) {
  return { scale, rotation, userUnit: 1, width: 300 * scale, height: 400 * scale,
    rawDims: { pageWidth: 300, pageHeight: 400 }, clone: viewport };
}

function page() {
  return {
    rotate: 0,
    cleanup() {},
    async getStructTree() { return null; },
    getViewport: viewport,
    render({ canvas }) {
      return {
        canvas, ...Promise.withResolvers(),
        cancel() { this.onError(new RenderingCancelledException('cancelled')); },
      };
    },
  };
}

function fixture() {
  const pdfPage = page();
  const view = new PDFPageView({
    id: 1, eventBus: new EventBus(), l10n: {}, annotationMode: 0, textLayerMode: 0,
    defaultViewport: pdfPage.getViewport({ scale: 1 }),
  });
  view.setPdfPage(pdfPage);
  function draw(scale) {
    view.update({ scale });
    const done = view.draw();
    return { task: view.renderTask, done };
  }
  return { view, draw };
}

test('interrupted zoom keeps the visible bitmap until the latest redraw commits', async () => {
  const { view, draw } = fixture();
  const first = draw(1);
  first.task.resolve();
  await first.done;
  const visible = first.task.canvas;
  const wrapper = visible.parentNode;
  const interrupted = draw(1.5);
  const latest = draw(0.8);
  assert.equal(wrapper.childNodes.length, 1);
  assert.equal(wrapper.childNodes[0], visible);
  assert.ok(visible.width > 0);
  assert.equal(interrupted.task.canvas.width, 0);
  interrupted.task.cancel();
  interrupted.task.resolve();
  await interrupted.done;
  assert.equal(view.renderingState, RenderingStates.RUNNING);
  assert.equal(wrapper.childNodes[0], visible);
  latest.task.resolve();
  await latest.done;
  assert.equal(wrapper.childNodes[0], latest.task.canvas);
  assert.equal(visible.width, 0);
  view.destroy();
  assert.equal(latest.task.canvas.width, 0);
});

test('a failed zoom releases the incomplete bitmap and preserves the last good page', async () => {
  const { view, draw } = fixture();
  const first = draw(1);
  first.task.resolve();
  await first.done;
  const failed = draw(1.25);
  failed.task.reject(new Error('raster failed'));
  await assert.rejects(failed.done, /raster failed/);
  assert.equal(view.canvas, first.task.canvas);
  assert.ok(view.canvas.parentNode);
  assert.equal(failed.task.canvas.width, 0);
  view.destroy();
});

test('switching documents with the same page number never reuses the old canvas', async () => {
  const { view, draw } = fixture();
  const first = draw(1);
  first.task.resolve();
  await first.done;
  const pending = draw(0.5);
  view.setPdfPage(page());
  assert.equal(view.canvas, null);
  assert.equal(view.div.childNodes.length, 0);
  assert.equal(first.task.canvas.width, 0);
  assert.equal(pending.task.canvas.width, 0);
  const current = draw(1);
  current.task.resolve();
  await current.done;
  pending.task.reject(new Error('late failure'));
  await pending.done;
  assert.equal(view.canvas, current.task.canvas);
  assert.ok(view.canvas.width > 0);
  view.destroy();
});

test('rapid zoom and document replacement release every superseded raster', async () => {
  const { view, draw } = fixture();
  for (let round = 0; round < 24; round++) {
    view.setPdfPage(page());
    const first = draw(1);
    first.task.resolve();
    await first.done;
    const visible = first.task.canvas;
    const pending = [];
    for (let step = 0; step < 20; step++) {
      pending.push(draw(step % 2 ? 0.75 : 1.4));
      assert.equal(visible.parentNode.childNodes.length, 1);
      assert.equal(pending.filter(({ task }) => task.canvas.width > 0).length, 1);
    }
    if (round % 2) view.destroy();
    else view.setPdfPage(page());
    assert.equal(visible.width, 0);
    for (const { task, done } of pending.reverse()) {
      assert.equal(task.canvas.width, 0);
      assert.equal(task.canvas.height, 0);
      if (round % 2) task.resolve();
      else task.reject(new RenderingCancelledException('late cancel'));
      await done;
    }
    assert.equal(view.canvas, null);
    assert.equal(view.div.childNodes.length, 0);
  }
});
