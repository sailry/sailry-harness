// Each native port is bound to a single conversation, never to a browser-wide
// debugger. Only the popup can expand site access. The host cannot grant itself
// access by supplying an arbitrary tab ID, URL, or script.
const sessions = new Map();
const backgroundTTL = 2 * 60 * 60 * 1000;

function siteURL(value) {
  try {
    const url = new URL(value);
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) return url;
  } catch {}
}

function live(g) {
  return sessions.get(g.key) === g && Date.now() < g.expires;
}

function stopBackground(g) {
  if (sessions.get(g.key) !== g) return;
  sessions.delete(g.key);
  void g.detach?.();
  clearTimeout(g.timer);
  g.resolve(false);
  g.port.disconnect();
  // Release, never destroy, a page the user may have taken over.
  g.tabs.clear();
  updateBadge();
  if (g.paired) notifyPopup();
}

function forgetBackgroundTab(id) {
  for (const g of sessions.values()) {
    for (const [key, tab] of g.tabs) {
      if (tab.id !== id) continue;
      g.tabs.delete(key);
      if (g.selected === key) g.selected = g.tabs.keys().next().value;
    }
  }
}
chrome.tabs.onRemoved.addListener(forgetBackgroundTab);
chrome.tabs.onDetached.addListener(forgetBackgroundTab);
chrome.tabs.onReplaced.addListener((_, removed) => forgetBackgroundTab(removed));

const allWebSites = {origins: ['https://*/*', 'http://*/*']};
const sitePermission = url => ({origins: [url.protocol + '//' + url.hostname + '/*']});
const inScope = (g, url) => g.allSites || g.sites.has(url.origin);

function setBlocked(g, origin) {
  if (g.blocked === origin) return;
  g.blocked = origin;
  updateBadge();
  notifyPopup();
}

function missingSite(g, url) {
  // A redirect may hide the destination until the browser grants access.
  if (live(g)) setBlocked(g, url?.origin ?? true);
  return {error: 'site'};
}

chrome.permissions.onRemoved?.addListener(removed => {
  if (!removed.origins?.length) return;
  for (const g of sessions.values()) {
    if (g.allSites) {
      g.allSites = false;
      void g.detach?.();
    }
  }
  notifyPopup();
});

async function backgroundPopup(message) {
  if (message.kind === 'background-list') {
    return Array.from(sessions.values(), g => ({
      key: g.key, label: g.label, allSites: g.allSites, blocked: g.blocked,
      sites: [...g.sites], count: g.tabs.size, control: g.control, pending: !g.paired
    }));
  }
  const g = sessions.get(message.key);
  if (message.kind === 'background-stop') {
    if (g) stopBackground(g);
    return !!g;
  }
  if (message.kind === 'background-scope') {
    if (!g || !g.paired || !live(g)) return false;
    if (!await chrome.permissions.contains(allWebSites) || !live(g)) return false;
    g.allSites = true;
    setBlocked(g, null);
    return true;
  }
  if (message.kind === 'background-remove') {
    if (!g || g.allSites || !g.sites.delete(message.origin)) return false;
    void g.detach?.();
    if (!g.sites.size) stopBackground(g);
    return true;
  }
  const site = siteURL(message.origin);
  if (!site || site.origin !== message.origin) return false;
  if (message.kind === 'background-allow') {
    if (!g || !g.paired || !live(g) || g.blocked !== site.origin ||
        !await chrome.permissions.contains(sitePermission(site))) return false;
    if (!live(g) || g.blocked !== site.origin || (g.sites.size >= 16 && !g.sites.has(site.origin))) return false;
    g.sites.add(site.origin);
    setBlocked(g, null);
    return true;
  }
  const [current] = await chrome.tabs.query({active: true, currentWindow: true});
  if (!current || current.incognito || current.id !== message.tabId ||
      siteURL(current.url)?.origin !== site.origin ||
      !await chrome.permissions.contains(sitePermission(site))) return false;
  if (message.kind === 'background-add') {
    if (!g || !live(g) || !g.paired || g.sites.size >= 16) return false;
    g.sites.add(site.origin);
    if (g.blocked === true || g.blocked === site.origin) setBlocked(g, null);
    return true;
  }
  if (message.kind !== 'background-share' ||
      typeof message.code !== 'string' || !/^[0-9a-f]{32}$/.test(message.code) ||
      typeof message.control !== 'boolean') return false;
  const allSites = message.allSites === true;
  if (allSites && !await chrome.permissions.contains(allWebSites)) return false;
  if (sessions.size >= 4) return false;
  const port = chrome.runtime.connectNative('com.sailry.tab');
  return new Promise(resolve => {
    const session = {allSites, key: crypto.randomUUID(), label: message.code.slice(-6), sites: new Set([site.origin]), control: message.control,
      tabs: new Map(), windowId: current.windowId, expires: Date.now() + backgroundTTL, seq: 0, port, resolve};
    sessions.set(session.key, session);
    session.timer = setTimeout(() => stopBackground(session), 10000);
    port.onDisconnect.addListener(() => { void chrome.runtime.lastError; stopBackground(session); });
    port.onMessage.addListener(command => backgroundCommand(session, command));
    try { port.postMessage({code: message.code, control: message.control, background: true}); }
    catch { stopBackground(session); }
  });
}

async function backgroundCommand(g, command) {
  if (!live(g) || g.busy) return stopBackground(g);
  if (!g.paired) {
    if (!command?.paired) return stopBackground(g);
    clearTimeout(g.timer);
    g.timer = setTimeout(() => stopBackground(g), g.expires - Date.now());
    g.paired = true;
    updateBadge();
    g.resolve(true);
    return;
  }
  if (command?.id !== ++g.seq) return stopBackground(g);
  g.busy = true;
  let reply;
  try {
    reply = await runBackground(g, command.action, command.args);
  } catch {
    reply = {error: 'changed'};
  } finally {
    g.busy = false;
  }
  if (!live(g)) return stopBackground(g);
  try { g.port.postMessage({id: command.id, ...reply}); }
  catch { stopBackground(g); }
}

async function approved(g, url) {
  if (!url || !inScope(g, url)) return false;
  return await chrome.permissions.contains(sitePermission(url)) && live(g) && inScope(g, url);
}

async function runBackground(g, action, args) {
  const deny = {error: 'denied'};
  const success = extra => ({result: {success: true, ...extra}});
  const read = ['navigate', 'list_windows', 'switch_window', 'refresh', 'snapshot', 'page_info', 'extract_text'];
  const edit = ['screenshot', 'print_to_pdf', 'new_tab', 'close_window', 'click', 'type', 'clear', 'scroll'];
  if (!read.includes(action) && !(g.control && edit.includes(action))) return deny;
  if (action === 'list_windows') {
    return success({windows: [...g.tabs.keys()], current_window: g.selected ?? null, count: g.tabs.size});
  }
  if (action === 'switch_window') {
    if (!g.tabs.has(args.handle)) return deny;
    g.selected = args.handle;
    return success({switched_to: g.selected});
  }
  const owned = g.tabs.get(g.selected);
  const stillOwned = () => live(g) && owned && g.tabs.get(g.selected) === owned;
  if (action === 'new_tab' || action === 'navigate' && !owned) {
    if (g.tabs.size >= 12) return deny;
    const url = siteURL(args.url);
    if (!url) return {error: 'site'};
    if (!await approved(g, url)) return missingSite(g, url);
    const tab = await chrome.tabs.create({windowId: g.windowId, active: false, url: url.href});
    if (!live(g) || tab.incognito || tab.windowId !== g.windowId || !Number.isInteger(tab.id)) return deny;
    g.selected = crypto.randomUUID();
    g.tabs.set(g.selected, {id: tab.id});
    return success({window_handle: g.selected, url: url.href});
  }
  if (!owned) return deny;
  const tab = await chrome.tabs.get(owned.id);
  if (!stillOwned() || tab.incognito || tab.windowId !== g.windowId) return deny;
  if (action === 'close_window') {
    if (tab.active) return deny;
    await chrome.tabs.remove(owned.id);
    forgetBackgroundTab(owned.id);
    return success({});
  }
  async function navigate(address) {
    const url = siteURL(address);
    if (!url) return {error: 'site'};
    if (!await approved(g, url)) return missingSite(g, url);
    if (!stillOwned()) return deny;
    await chrome.tabs.update(owned.id, {url: url.href});
    return success({url: url.href, window_handle: g.selected});
  }
  if (action === 'navigate') return navigate(args.url);
  if (tab.status === 'loading' || tab.pendingUrl) return {error: 'loading'};
  const url = siteURL(tab.url);
  if (!await approved(g, url)) return missingSite(g, url);
  if (g.blocked === true || g.blocked === url.origin) setBlocked(g, null);
  if (!stillOwned() || tab.discarded) return deny;
  if (action === 'refresh') {
    await chrome.tabs.reload(owned.id);
    return success({});
  }
  // Pin document identity across the permission check and the page operation.
  const [frame] = await chrome.scripting.executeScript({
    target: {tabId: owned.id, frameIds: [0]}, world: 'ISOLATED', func: () => location.href
  });
  if (!frame?.documentId || frame.frameId !== 0 || frame.result !== tab.url ||
      !stillOwned() || !inScope(g, url)) return deny;
  if (action === 'screenshot' || action === 'print_to_pdf') {
    return capturePage(g, owned.id, frame.documentId, tab.url, action, args, async () => {
      if (!stillOwned() || !await approved(g, url)) return false;
      const current = await chrome.tabs.get(owned.id);
      return stillOwned() && current.windowId === g.windowId && !current.incognito && !current.discarded &&
        !current.pendingUrl && current.status === 'complete' && current.url === tab.url && inScope(g, url);
    });
  }
  const [response] = await chrome.scripting.executeScript({
    target: {tabId: owned.id, documentIds: [frame.documentId]}, world: 'ISOLATED',
    func: runPageAction, args: [tab.url, action, args, g.key, true]
  });
  if (!stillOwned() || !inScope(g, url) || response?.frameId !== 0 ||
      response.documentId !== frame.documentId || !response.result) return {error: 'changed'};
  if (response.result.follow) return navigate(response.result.follow);
  return response.result;
}
