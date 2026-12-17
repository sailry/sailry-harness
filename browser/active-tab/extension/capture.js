// Only these two exports use the debugger. Never forward arbitrary commands,
// target IDs, or CDP options supplied by a conversation.
async function capturePage(g, tabId, documentId, href, action, args, authorized) {
  const denied = {error: 'denied'};
  const failed = {error: 'capture'};
  if (!g.control || !['screenshot', 'print_to_pdf'].includes(action)) return denied;
  const target = {tabId};
  const current = async () => {
    if (!await authorized()) return false;
    const [frame] = await chrome.scripting.executeScript({
      target: {tabId, frameIds: [0]}, world: 'ISOLATED', func: () => location.href
    });
    return frame?.frameId === 0 && frame.documentId === documentId && frame.result === href && await authorized();
  };
  let attached = false;
  async function detach() {
    if (!attached) return;
    attached = false;
    try { await chrome.debugger.detach(target); } catch {}
  }
  try {
    if (!await current()) return denied;
    await chrome.debugger.attach(target, '1.3');
    attached = true;
    g.detach = detach;
    if (!await current() || !attached) return denied;
    let response;
    const pdf = action === 'print_to_pdf';
    if (pdf) {
      const scale = args.scale ?? 1;
      if (!Number.isFinite(scale) || scale < 0.1 || scale > 2) return denied;
      response = await chrome.debugger.sendCommand(target, 'Page.printToPDF', {scale, landscape: args.landscape === true});
    } else {
      const params = {format: 'png', fromSurface: true, captureBeyondViewport: false};
      if (args.full_page === true) {
        const metrics = await chrome.debugger.sendCommand(target, 'Page.getLayoutMetrics');
        const width = Math.ceil(metrics.cssContentSize.width);
        const height = Math.ceil(metrics.cssContentSize.height);
        if (!(width > 0 && height > 0 && width * height <= 32000000) || width > 32768 || height > 32768) return failed;
        params.clip = {x: 0, y: 0, width, height, scale: 1};
        params.captureBeyondViewport = true;
        if (!await current() || !attached) return denied;
      }
      response = await chrome.debugger.sendCommand(target, 'Page.captureScreenshot', params);
    }
    if (!await current() || !attached) return denied;
    const data = response?.data;
    if (!data || typeof data !== 'string' || data.length > 4 * Math.ceil(20 * 1024 * 1024 / 3)) return failed;
    return {result: {success: true, [pdf ? 'pdf_base64' : 'base64_image']: data}};
  } catch {
    return failed;
  } finally {
    await detach();
    if (g.detach === detach) delete g.detach;
  }
}
