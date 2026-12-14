import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';

// Run after npm run build with CHROME_BIN pointing to a local Chromium binary.
// Use a self-contained vector PDF to exercise the production worker and viewer.
function pdf(color) {
  const stream = color + ' rg 0 0 612 792 re f\n';
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Count 12 /Kids [' + Array.from({ length: 12 }, (_, i) => (4 + i) + ' 0 R').join(' ') + '] >>',
    '<< /Length ' + stream.length + ' >>\nstream\n' + stream + 'endstream',
    ...Array(12).fill('<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources <<>> /Contents 3 0 R >>'),
  ];
  let doc = '%PDF-1.4\n', xref = 'xref\n0 ' + (objects.length + 1) + '\n0000000000 65535 f \n';
  for (const [i, object] of objects.entries()) {
    xref += String(doc.length).padStart(10, '0') + ' 00000 n \n';
    doc += (i + 1) + ' 0 obj\n' + object + '\nendobj\n';
  }
  return doc + xref + 'trailer\n<< /Root 1 0 R /Size ' + (objects.length + 1) + ' >>\nstartxref\n' + doc.length + '\n%%EOF\n';
}

async function exercise() {
  const frame = document.querySelector('iframe');
  const tick = () => new Promise(resolve => requestAnimationFrame(resolve));
  async function wait(get, label) {
    const start = performance.now();
    while (!get()) {
      if (performance.now() - start > 6000) throw Error(label + ': ' + frame.contentDocument.body.innerText.slice(0, 120));
      await tick();
    }
    return get();
  }
  const results = [];
  for (let round = 0; round < 3; round++) {
    const name = round % 2 ? 'green.pdf' : 'red.pdf';
    frame.src = '/index.html?file=/' + name + '&name=' + name;
    await new Promise(resolve => frame.onload = resolve);
    const win = frame.contentWindow, doc = frame.contentDocument;
    const page = n => doc.querySelector('.page[data-page-number="' + n + '"]');
    const canvas = n => page(n)?.querySelector('.canvasWrapper canvas');
    await wait(() => canvas(1), 'initial raster');
    const channel = round % 2;
    await wait(() => canvas(1)?.getContext('2d').getImageData(10, 10, 1, 1).data[channel] === 255 &&
      canvas(1).getContext('2d').getImageData(10, 10, 1, 1).data[1 - channel] === 0, 'wrong document');
    const initial = canvas(1).width;
    const wheel = deltaY => page(1).dispatchEvent(new win.WheelEvent('wheel', { bubbles: true, cancelable: true, ctrlKey: true, deltaY }));
    wheel(-120);
    await wait(() => canvas(1)?.width > initial * 1.15, 'zoom in');
    wheel(120);
    await wait(() => Math.abs(canvas(1)?.width - initial) < 5, 'zoom out');
    for (let step = 0; step < 12; step++) {
      wheel(step % 2 ? 110 : -110);
      await tick();
    }
    wheel(-370);
    await wait(() => canvas(1)?.width > initial * 1.4, 'zoom');
    await wait(() => Math.abs(canvas(1)?.width - page(1).clientWidth * win.devicePixelRatio) < 5, 'full resolution');
    // Hold references intentionally to distinguish explicit release from GC.
    // Report sampled RGBA backing bytes, not the browser's process memory.
    let peak = 0, count = 0;
    const seen = new Set();
    const bytes = () => [...seen].reduce((n, c) => n + c.width * c.height * 4, 0);
    for (let n = 1; n <= 12; n++) {
      page(n).scrollIntoView({ block: 'center' });
      await wait(() => canvas(n)?.width > initial * 1.4, 'page ' + n);
      await tick();
      for (const c of doc.querySelectorAll('.canvasWrapper canvas')) seen.add(c);
      peak = Math.max(peak, bytes());
      count = Math.max(count, [...seen].filter(c => c.width).length);
    }
    wheel(150);
    await tick();
    win.dispatchEvent(new win.PageTransitionEvent('pagehide'));
    await wait(() => win.workerStopped, 'worker teardown');
    results.push({ peak, count, retained: bytes() });

    // Close another preview while its worker is still starting.
    frame.src = '/index.html?file=/' + name + '&name=' + name + '&interrupt';
    await new Promise(resolve => frame.onload = resolve);
    await wait(() => frame.contentWindow.workerStopped, 'cancelled worker teardown');
    if (!frame.contentWindow.closedPreview) throw Error('missed worker startup');
    if (frame.contentWindow.loadedAfterClose) throw Error('started document after close');
  }
  return results;
}

const chrome = process.env.CHROME_BIN;
test('PDF viewer releases backing stores across repeated zoom, scroll and document switches', { skip: !chrome, timeout: 60000 }, async t => {
  const profile = await mkdtemp(join(tmpdir(), 'sailry-pdf-'));
  const result = Promise.withResolvers();
  const server = createServer(async (req, res) => {
    const path = new URL(req.url, 'http://localhost').pathname;
    if (path === '/') {
      res.setHeader('Content-Type', 'text/html');
      res.end(`<iframe width="850" height="600"></iframe><script>
        const report = value => fetch('/result', {method: 'POST', body: JSON.stringify(value)});
        (${exercise})().then(report, e => report({error:String(e)}));
      </script>`);
    } else if (path === '/result') {
      let data = '';
      for await (const chunk of req) data += chunk;
      res.end();
      result.resolve(JSON.parse(data));
    } else if (path === '/red.pdf' || path === '/green.pdf') {
      res.setHeader('Content-Type', 'application/pdf');
      res.end(pdf(path === '/red.pdf' ? '1 0 0' : '0 1 0'));
    } else {
      const types = { html: 'text/html', js: 'text/javascript', mjs: 'text/javascript', css: 'text/css', wasm: 'application/wasm' };
      try {
        const data = await readFile(new URL('./dist' + path, import.meta.url));
        res.setHeader('Content-Type', types[path.split('.').pop()] || 'application/octet-stream');
        if (path === '/index.html') {
          // Observe the real worker without replacing PDF.js or its rasterizer.
          res.end(data.toString().replace('<head>', `<head><script>
            window.Worker = class extends Worker {
              constructor(...args) {
                super(...args);
                if (location.search.includes('interrupt')) queueMicrotask(() => {
                  window.closedPreview = true;
                  window.dispatchEvent(new PageTransitionEvent('pagehide'));
                });
              }
              postMessage(message, ...args) {
                if (window.closedPreview && message?.action === 'GetDocRequest') window.loadedAfterClose = true;
                super.postMessage(message, ...args);
              }
              terminate() {
                super.terminate();
                window.workerStopped = true;
              }
            };
          </script>`));
        } else res.end(data);
      } catch { res.writeHead(404).end(); }
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const child = spawn(chrome, ['--headless', '--window-size=1920,1400', '--screen-info={3840x2160}', '--no-first-run', '--disable-background-networking', '--disable-extensions',
    '--force-device-scale-factor=1', '--user-data-dir=' + profile, 'http://127.0.0.1:' + server.address().port + '/'], { stdio: 'ignore' });
  child.on('error', result.reject);
  child.on('exit', code => result.reject(Error('Chrome exited: ' + code)));
  t.after(async () => {
    child.kill();
    if (child.exitCode == null && child.signalCode == null && child.pid) await once(child, 'exit');
    server.closeAllConnections();
    server.close();
    await rm(profile, { recursive: true, force: true, maxRetries: 3 });
  });
  const rounds = await result.promise;
  t.diagnostic(JSON.stringify(rounds));
  assert.ifError(rounds.error);
  assert.equal(rounds.length, 3);
  for (const round of rounds) {
    assert.equal(round.retained, 0);
    assert.ok(round.count > 0 && round.count <= 4);
  }
});
