// @file-viewer/renderer-pdf 3.3.7 embeds PDF.js 5.4.624. Its normal redraw
// already swaps canvases atomically, but cancelling a redraw removes BOTH.
// Keep the fix local to the bundled viewer and fail loudly on upstream changes.
export function pdfZoomPlugin() {
  const viewer = '/@file-viewer/renderer-pdf/dist/vendor/pdfjs/legacy/web/pdf_viewer.mjs';
  const renderer = '/@file-viewer/renderer-pdf/dist/pdf.js';
  let patched = false;
  let workerPatched = false;
  return {
    name: 'sailry-pdf-zoom',
    transform(code, id) {
      if (!id.endsWith(viewer) && !id.endsWith(renderer)) return null;
      function replace(target, replacement) {
        if (!code.includes(target) || code.indexOf(target) !== code.lastIndexOf(target)) {
          throw new Error(`Unexpected PDF.js viewer: ${target}`);
        }
        code = code.replace(target, replacement);
      }

      // The worker is not yet owned by a loading task during initialization.
      // Don't copy or send the PDF if its preview was closed while awaiting it.
      if (id.endsWith(renderer)) {
        const create = 'const worker = bundledFallback ? await createBundledPdfFakeWorker() : await createPdfWorker();';
        replace(create, `${create}
                if (destroyed || requestVersion !== loadVersion) {
                    worker?.destroy();
                    throw new DOMException('PDF preview closed', 'AbortError');
                }`);
        workerPatched = true;
        return { code, map: null };
      }

      // Keep the visible pages and one spread for PDF.js pre-rendering.
      // Its default ten-page minimum can retain ten full-resolution bitmaps.
      replace('Math.max(DEFAULT_CACHE_SIZE, 2 * numVisiblePages + 1)', 'numVisiblePages + 2');
      // Dropping the page array only releases backing stores at the next GC.
      // Eviction calls PDFPageView.destroy(), including pending and detail views.
      replace(`this._cancelRendering();
      this._resetView();`, `this._cancelRendering();
      this.#buffer.resize(0);
      this._resetView();`);
      replace(`this.#ensurePdfPageLoaded(pageView).then(() => {
        this.renderingQueue.renderView(pageView);`, `this.#ensurePdfPageLoaded(pageView).then(() => {
        if (this._pages[pageView.id - 1] !== pageView) return;
        this.renderingQueue.renderView(pageView);`);

      // The previous viewport belongs to the visible bitmap, not the new scale.
      replace('this.#originalViewport = viewport;', `const prevViewport = this.#originalViewport;
    const prevRestrictedScaling = this.#hasRestrictedScaling;
    this.#originalViewport = viewport;`);
      replace(`prevCanvas?.remove();
      this._resetCanvas();`, `this._resetCanvas();
      if (prevCanvas?.parentNode === canvasWrapper) {
        if (this.pdfPage === pdfPage) {
          this.canvas = prevCanvas;
          this.#originalViewport = prevViewport;
          this.#hasRestrictedScaling = prevRestrictedScaling;
        } else {
          prevCanvas.remove();
          prevCanvas.width = prevCanvas.height = 0;
        }
      }`);

      // PDF.js cancels synchronously. A late callback or promise settlement must
      // not use another task's shared showCanvas, error or rendering state.
      replace('async _drawCanvas(options, onCancel, onFinish)',
        'async _drawCanvas(options, onCancel, onFinish, keepOnError = false)');
      replace(`}).then(async () => {
      if (this.renderingState !== RenderingStates.FINISHED) {`, `}, !!prevCanvas).then(async () => {
      if (this.pdfPage !== pdfPage || this.viewport !== viewport || this.renderingState !== RenderingStates.FINISHED) {`);
      replace(`renderTask.onContinue = this.#renderContinueCallback;
    renderTask.onError = error => {`, `renderTask.onContinue = cont => {
      if (this.renderTask === renderTask) this.#renderContinueCallback(cont);
    };
    renderTask.onError = error => {
      if (this.renderTask !== renderTask) return;`);
      replace(`await renderTask.promise;
      this.#showCanvas?.(true);`, `await renderTask.promise;
      if (this.renderTask !== renderTask) return;
      this.#showCanvas?.(true);`);
      replace(`} catch (e) {
      if (e instanceof RenderingCancelledException) {
        return;
      }
      error = e;
      this.#showCanvas?.(true);`, `} catch (e) {
      if (this.renderTask !== renderTask || e instanceof RenderingCancelledException) return;
      error = e;
      if (keepOnError) {
        onCancel();
      } else {
        this.#showCanvas?.(true);
      }`);
      replace(`this.#renderError = error;
      if (renderTask === this.renderTask) {`, `if (renderTask === this.renderTask) {
        this.#renderError = error;
        this.#showCanvas = null;`);
      replace('this.renderTask.cancel(cancelExtraDelay);', `this.renderTask.cancel(cancelExtraDelay);
      this.#showCanvas = null;`);
      patched = true;
      return { code, map: null };
    },
    generateBundle() {
      if (!patched) throw new Error('PDF.js viewer not found for Sailry PDF zoom');
      if (!workerPatched) throw new Error('PDF renderer not found for Sailry PDF cancellation');
    },
  };
}
