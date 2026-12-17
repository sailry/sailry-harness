const actions = document.querySelector('#actions');
const send = message => chrome.runtime.sendMessage(message);
let messages = {};
const t = (key, fallback) => messages[key] || fallback;
const hostName = origin => new URL(origin).host;
const permission = site => ({origins: [site.protocol + '//' + site.hostname + '/*']});

const allSitesPermission = {origins: ['https://*/*', 'http://*/*']};
const allowAll = () => t('allowAll','Allow all websites');
const scopeTip = () => t('scopeTip','Applies to future connections. Sailry only controls background tabs it opens.');
const revokeAll = () => button(actions, t('revoke','Revoke all website permissions'),
  () => chrome.permissions.remove(allSitesPermission));

function display(sky, label, title, text) {
  paintScene(sky);
  const status = document.querySelector('.status');
  status.dataset.tone = ['ready', 'wait', 'live'][sky];
  status.textContent = label;
  document.querySelector('h1').textContent = title;
  document.querySelector('p').textContent = text;
  actions.replaceChildren();
}

function button(parent, text, handler, style = '') {
  const element = document.createElement('button');
  element.textContent = text;
  element.className = style;
  element.onclick = async () => {
    for (const other of actions.querySelectorAll('button')) other.disabled = true;
    try {
      if (!await handler()) {
        for (const other of actions.querySelectorAll('button')) other.disabled = false;
        document.querySelector('p').textContent = t('update','Check permissions and try again.');
        return;
      }
      await refresh(false);
    } catch {
      await refresh(false, true).catch(unavailable);
    }
  };
  parent.append(element);
}

function row(parent, name, title, handler) {
  const line = document.createElement('div');
  line.className = 'row';
  const label = document.createElement('span');
  label.textContent = name;
  line.append(label);
  button(line, title, handler);
  parent.append(line);
}

function unavailable() {
  display(1, t('offline','Offline'), t('failed','Could not connect'),
    t('host','Register the local host in Sailry browser settings.'));
}

function connected(list, site, tabId, allSites) {
  const first = list[0];
  const many = list.length > 1;
  const blocked = list.find(item => item.blocked)?.blocked;
  const title = many ? list.length + ' ' + t('sessions','connected sessions')
    : first.allSites ? t('cross','Cross-site access is on')
    : t('shared','Sharing') + ' ' + hostName(first.sites[0]);
  const hint = many ? t('many','You can stop each session separately.')
    : !first.control ? t('read','This session can only read the page.')
    : first.allSites ? t('crossTip','New background tabs can visit websites without another prompt. Disconnects after 10 minutes idle.')
    : first.key ? t('background','Allow all websites once to work across sites on future connections.')
    : t('page','Sailry can read, click, type and take screenshots. Switching tabs or navigating ends access.');
  if (blocked) {
    display(1, t('access','Access needed'), many ? title :
      blocked === true ? t('unknown','Check the destination site') : blocked,
      blocked === true ? t('hidden','Check the destination in your browser. Restricted pages are unavailable.')
        : t('blocked','Allow the site, then return to Sailry to retry. Your other tabs stay private.'));
  } else display(2, t('live','Connected'), title, hint);
  for (const item of list) {
    const stop = () => send(item.key ? {kind:'background-stop', key:item.key} : {kind:'stop'});
    const label = item.key ? item.label : t('current','Current page');
    if (many) row(actions, label + ' / ' + (item.allSites ? t('enabled','All websites allowed') : hostName(item.sites[0])), t('stop','Stop sharing'), stop);
    if (item.key && !item.pending) {
      const origin = item.blocked;
      if (typeof origin === 'string' && (item.sites.length < 16 || item.sites.includes(origin))) {
        button(actions, many ? t('allow','Allow') + ' ' + origin : t('allowSite','Allow this site'), async () =>
          await chrome.permissions.request(permission(new URL(origin))) &&
          send({kind:'background-allow', key:item.key, origin}), 'primary');
      }
      if (!item.allSites) {
        button(actions, allowAll() + (many ? ' / ' + label : ''), async () =>
          (allSites || await chrome.permissions.request(allSitesPermission)) &&
          send({kind:'background-scope', key:item.key}), origin ? '' : 'primary');
      }
    }
    if (!many) button(actions, t('stop','Stop sharing'), stop, 'stop');
    if (!item.key || item.pending || item.allSites || (item.sites.length === 1 && (!site || item.sites.includes(site.origin)))) continue;
    const details = document.createElement('details');
    const summary = document.createElement('summary');
    summary.textContent = t('manage','Manage sites') + (many ? ' / ' + label : '');
    details.append(summary);
    for (const origin of item.sites) {
      row(details, origin, t('remove','Remove'), () => send({kind:'background-remove', key:item.key, origin}));
    }
    if (site && item.sites.length < 16 && !item.sites.includes(site.origin)) {
      row(details, site.origin, t('add','Add site'), async () =>
        await chrome.permissions.request(permission(site)) &&
        send({kind:'background-add', key:item.key, origin:site.origin, tabId}));
    }
    actions.append(details);
  }
  if (allSites && list.some(item => item.key)) revokeAll();
}

function matching() {
  display(1, t('connecting','Connecting'), t('matching','Connecting to Sailry'),
    t('waiting','Checking for a local conversation request…'));
}

async function refresh(discover, failed = false) {
  const [tab] = await chrome.tabs.query({active:true, currentWindow:true});
  const url = !tab?.incognito && /^https?:/.test(tab?.url) ? new URL(tab.url) : null;
  const site = url && !url.username && !url.password ? url : null;
  const [list, active, allSites] = await Promise.all([
    send({kind:'background-list'}), send({kind:'inspect'}), chrome.permissions.contains(allSitesPermission)
  ]);
  if (active?.shared || active?.pending) list.unshift({...active, sites:[active.origin]});
  // Read the pending snapshot only for the initial toolbar invocation.
  const requests = discover
    ? await chrome.runtime.sendNativeMessage('com.sailry.tab', {discover:true}).catch(() => null)
    : [];
  if (!Array.isArray(requests) && !list.length) return unavailable();
  if (list.length) {
    connected(list, site, tab?.id, allSites);
    if (failed) document.querySelector('p').textContent = t('update','Check permissions and try again.');
  } else if (failed) {
    display(1, t('offline','Offline'), t('failed','Could not connect'),
      t('retry','Check site permissions and your request, then reopen Sailry Browser.'));
  } else if (!requests.length) {
    display(0, allSites ? t('enabled','All websites allowed') : t('ready','Ready'), t('title','Let Sailry use your browser'),
      allSites ? t('intro','Try asking your assistant in Sailry\n“Save this page as a PDF.”') : scopeTip());
    if (allSites) revokeAll();
    else button(actions, allowAll(), () => chrome.permissions.request(allSitesPermission), 'primary');
  }
  // Discover once per toolbar click. Stopping, revoking, and status refreshes
  // must never reconnect or silently replace a live session.
  if (!requests?.length) return;
  if (!site) {
    if (!list.length) display(0, t('ready','Ready'), t('open','Open the target site'),
      t('openTip','Click Sailry Browser on the page you want to use.'));
    return;
  }
  const connect = async (request, prompt, broad = allSites) => {
    if (request.background && prompt && !allSites && !await chrome.permissions.request(broad ? allSitesPermission : permission(site))) return false;
    if (!list.length) matching();
    const grant = {code:request.code, control:true};
    if (request.background) return send({...grant, kind:'background-share', allSites:broad, tabId:tab.id, origin:site.origin});
    if (!active?.documentId || active.id !== tab.id || active.href !== tab.url) return false;
    return send({...grant, kind:'share', state:active});
  };
  if (!list.length && !active?.documentId && !requests.some(request => request.background)) {
    display(1, t('offline','Offline'), t('open','Open the target site'),
      t('retry','Check site permissions and your request, then reopen Sailry Browser.'));
    return;
  }
  if (requests.length > 1 || list.length) {
    if (!list.length) display(1, t('connecting','Connecting'), t('choose','Multiple requests'),
      t('chooseTip','Match the request number in your Sailry conversation.'));
    for (const request of requests) {
      if (!request.background && !active?.documentId) continue;
      button(actions, t('request','Connect request') + ' ' + request.code.slice(-6), () => connect(request, true));
    }
    return;
  }
  const request = requests[0];
  if (request.background && !allSites && !await chrome.permissions.contains(permission(site))) {
    display(1, t('setup','First connection'), site.host, scopeTip());
    button(actions, allowAll(), () => connect(request, true, true), 'primary');
    button(actions, t('connect','Only connect to') + ' ' + site.host, () => connect(request, true, false));
    return;
  }
  const ok = await connect(request, false).catch(() => false);
  await refresh(false, !ok);
}

async function init() {
  if (chrome.i18n.getUILanguage().startsWith('zh')) {
    messages = await fetch('popup.zh-CN.json').then(r => r.json());
    document.documentElement.lang = 'zh-CN';
  }
  matching();
  await refresh(true);
  chrome.runtime.onMessage.addListener((message, sender) => {
    if (sender.id === chrome.runtime.id && message?.kind === 'session-changed') refresh(false).catch(unavailable);
  });
}
init().catch(unavailable);
