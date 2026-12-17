// The extension has no persistent state or page-facing message listener.
importScripts('page.js', 'capture.js', 'background.js');
let grant, confirming;

function updateBadge() {
  const count = typeof sessions === 'undefined' ? 0 : sessions.size;
  const blocked = count && [...sessions.values()].some(g => g.blocked);
  const text = blocked ? '!' : count ? String(count + Number(!!grant)) : grant ? (grant.control ? 'ON' : 'READ') : '';
  chrome.action.setBadgeText({text});
}

function notifyPopup() {
  // The popup is normally closed.
  chrome.runtime.sendMessage?.({kind:'session-changed'}).catch(() => {});
}

function revoke(g = grant) {
  if (!g) {
    confirming = undefined;
    return;
  }
  if (grant !== g) return;
  grant = undefined;
  void g.detach?.();
  clearTimeout(g.timer);
  g.resolve(false);
  updateBadge();
  g.port.disconnect();
  if (g.paired) notifyPopup();
}

chrome.tabs.onActivated.addListener(({windowId, tabId}) => {
  const target = grant ?? confirming;
  if (target && target.windowId === windowId && target.id !== tabId) revoke();
});
chrome.tabs.onUpdated.addListener((id, change) => {
  if ((grant ?? confirming)?.id === id && (change.status === 'loading' || 'url' in change || change.discarded)) revoke();
});
chrome.tabs.onRemoved.addListener(id => { if ((grant ?? confirming)?.id === id) revoke(); });
chrome.tabs.onDetached.addListener(id => { if ((grant ?? confirming)?.id === id) revoke(); });
chrome.tabs.onReplaced.addListener((_, id) => { if ((grant ?? confirming)?.id === id) revoke(); });
chrome.windows.onFocusChanged.addListener(id => {
  // Allow switching to Sailry to send a command, not to a different browser window.
  const target = grant ?? confirming;
  if (target && id !== chrome.windows.WINDOW_ID_NONE && id !== target.windowId) revoke();
});

function validTab(tab) {
  if (!tab?.active || tab.incognito || tab.status !== 'complete' || !tab.url) return false;
  const url = new URL(tab.url);
  return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password;
}

async function inspect(attempt) {
  if (grant) return {shared: grant.paired === true, pending: !grant.paired, origin: grant.origin, control: grant.control};
  if (confirming && !attempt) return {pending: true, origin: confirming.origin};
  const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
  if (!validTab(tab)) return;
  if (attempt && (confirming !== attempt || tab.id !== attempt.id || tab.windowId !== attempt.windowId || tab.url !== attempt.href)) return;
  // Capture document identity without reading page contents. The page cannot
  // substitute an iframe or another same-origin document during confirmation.
  const [frame] = await chrome.scripting.executeScript({
    target: {tabId: tab.id, frameIds: [0]}, world: 'ISOLATED',
    func: () => location.href
  });
  if (!frame?.documentId || frame.frameId !== 0 || frame.result !== tab.url) return;
  return {id: tab.id, windowId: tab.windowId, documentId: frame.documentId, href: tab.url, origin: new URL(tab.url).origin};
}

async function check(g) {
  const tab = await chrome.tabs.get(g.id);
  if (grant !== g || Date.now() >= g.expires || !validTab(tab) || tab.windowId !== g.windowId || tab.url !== g.href) {
    throw new Error('Tab unavailable');
  }
}

async function perform(g, command) {
  if (grant !== g) return;
  if (!g.paired) {
    if (command?.paired !== true) return revoke(g);
    try { await check(g); } catch { return revoke(g); }
    if (grant !== g) return;
    clearTimeout(g.timer);
    g.timer = setTimeout(() => revoke(g), Math.max(0, g.expires - Date.now()));
    g.paired = true;
    updateBadge();
    g.resolve(true);
    return;
  }
  if (g.busy || command?.id !== ++g.seq) return revoke(g);
  g.busy = true;
  try {
    await check(g);
    if (grant !== g) return;
    if (command.action === 'screenshot' || command.action === 'print_to_pdf') {
      const reply = await capturePage(g, g.id, g.documentId, g.href, command.action, command.args, async () => {
        await check(g);
        return grant === g;
      });
      await check(g);
      if (grant === g) g.port.postMessage({id: command.id, ...reply});
      return;
    }
    const read = ['page_info', 'snapshot', 'extract_text'].includes(command.action);
    if (!read && !(g.control && ['scroll', 'click', 'type', 'clear'].includes(command.action))) {
      g.port.postMessage({id: command.id, error: 'denied'});
      return;
    }
    const [frame] = await chrome.scripting.executeScript({
      target: {tabId: g.id, documentIds: [g.documentId]}, world: 'ISOLATED',
      func: runPageAction, args: [g.href, command.action, command.args, g.generation]
    });
    await check(g);
    if (grant !== g) return;
    if (frame?.frameId !== 0 || frame.documentId !== g.documentId || !frame.result) return revoke(g);
    g.port.postMessage({id: command.id, ...frame.result});
  } catch {
    revoke(g);
  } finally {
    g.busy = false;
  }
}

async function share({state, code, control}) {
  if (grant || confirming || !state?.documentId || typeof code !== 'string' || !/^[0-9a-f]{32}$/.test(code) || typeof control !== 'boolean') return false;
  // Stop or a target change during either await in inspect must invalidate
  // this confirmation even if the user returns before the query resolves.
  const attempt = confirming = {...state};
  let current;
  try {
    current = await inspect(attempt);
    if (confirming !== attempt || !current || Object.keys(current).some(key => current[key] !== state[key])) return false;
  } finally {
    if (confirming === attempt) confirming = undefined;
  }
  const port = chrome.runtime.connectNative('com.sailry.tab');
  return new Promise(resolve => {
    const g = grant = {...current, port, control, resolve, generation: crypto.randomUUID(), expires: Date.now() + 600000, seq: 0};
    g.timer = setTimeout(() => revoke(g), 10000);
    port.onDisconnect.addListener(() => { void chrome.runtime.lastError; revoke(g); });
    port.onMessage.addListener(command => perform(g, command));
    try { port.postMessage({code, control}); } catch { revoke(g); }
  });
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id || sender.url !== chrome.runtime.getURL('popup.html')) return;
  if (['background-list', 'background-share', 'background-stop', 'background-add', 'background-remove', 'background-scope', 'background-allow'].includes(message.kind)) {
    backgroundPopup(message).then(respond, () => respond(false));
    return true;
  }
  if (message.kind === 'stop') { revoke(); respond(true); return; }
  if (message.kind !== 'inspect' && message.kind !== 'share') return;
  (message.kind === 'inspect' ? inspect() : share(message)).then(respond, () => respond(false));
  return true;
});
