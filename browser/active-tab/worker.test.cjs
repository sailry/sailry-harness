const {test} = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const {execFileSync} = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const source = file => fs.readFileSync(path.join(__dirname, 'extension', file), 'utf8');

test('manifest pins the development, Chrome and Edge store origins with debugger and optional site access', () => {
  const manifest = JSON.parse(source('manifest.json'));
  const id = crypto.createHash('sha256').update(Buffer.from(manifest.key, 'base64')).digest('hex').slice(0, 32)
    .replace(/./g, digit => String.fromCharCode(97 + parseInt(digit, 16)));
  const host = JSON.parse(execFileSync('go', ['run', './cmd/sailry-tab-host', '--manifest'], {
    cwd: path.join(__dirname, '../..'), encoding: 'utf8'
  }));
  assert.deepEqual(host.allowed_origins, [`chrome-extension://${id}/`, "chrome-extension://eammlaihojbccpgdlapebjilbijfcfmj/", "chrome-extension://dhfflhebjclegfiihfcndifgiblolpbl/"]);
  assert.equal(host.name, 'com.sailry.tab');
  assert.equal(host.type, 'stdio');
  assert.ok(path.isAbsolute(host.path));
  assert.deepEqual(manifest.permissions, ['activeTab', 'scripting', 'nativeMessaging', 'debugger']);
  assert.deepEqual(manifest.optional_host_permissions, ['https://*/*', 'http://*/*']);
  assert.equal(manifest.incognito, 'not_allowed');
  for (const key of ['content_scripts', 'externally_connectable', 'host_permissions', 'optional_permissions']) assert.ok(!(key in manifest));
});

function setup() {
  const event = () => ({addListener(fn) { this.emit = fn; }});
  const port = {onMessage: event(), onDisconnect: event(), sent: [], disconnect() { this.closed = true; }, postMessage(msg) { this.sent.push(msg); }};
  const tab = {id: 4, windowId: 1, active: true, status: 'complete', url: 'https://site.test/a'};
  const chrome = {
    tabs: {onActivated: event(), onUpdated: event(), onDetached: event(), onRemoved: event(), onReplaced: event(),
      async query() { return [tab]; }, async get(id) { assert.equal(id, tab.id); return tab; }},
    windows: {WINDOW_ID_NONE: -1, onFocusChanged: event()},
    runtime: {id: 'extension', getURL: x => 'mock:' + x, onMessage: event(), connectNative: () => port},
    action: {setBadgeText() {}},
    scripting: {documentId: 'doc', calls: 0, async executeScript({target, args, world}) {
      assert.equal(target.tabId, 4);
      assert.equal(world, 'ISOLATED');
      if (args) {
        this.calls++;
        assert.equal(target.documentIds[0], 'doc');
        if (this.documentId !== 'doc') throw Error('document changed');
      }
      return [{frameId: 0, documentId: this.documentId, result: args ? {result: {success: true}} : tab.url}];
    }}
  };
  const timers = new Map();
  const context = vm.createContext({chrome, crypto, URL, importScripts() {},
    setTimeout(fn, ms) { timers.set(fn, ms); return fn; }, clearTimeout(fn) { timers.delete(fn); }});
  vm.runInContext(source('page.js'), context);
  vm.runInContext(source('capture.js'), context);
  vm.runInContext(source('worker.js'), context);
  const send = msg => new Promise(resolve => chrome.runtime.onMessage.emit(msg, {id: 'extension', url: 'mock:popup.html'}, resolve));
  async function pair(control) {
    const state = await send({kind: 'inspect'});
    const promise = send({kind: 'share', state, code: 'a'.repeat(32), control});
    await new Promise(setImmediate);
    assert.equal(port.sent.length, 1);
    await port.onMessage.emit({paired: true});
    assert.ok(await promise);
  }
  return {port, chrome, tab, send, pair, context, timers};
}

test('deny stale confirmation, restricted URLs and a forged sender', async () => {
  const {send, tab, chrome, port} = setup();
  const state = await send({kind: 'inspect'});
  chrome.scripting.documentId = 'replacement';
  assert.equal(await send({kind: 'share', state, code: 'a'.repeat(32), control: true}), false);
  for (const url of ['file:///tmp/example', 'chrome://settings', 'https://name:pass@site.test']) {
    tab.url = url;
    assert.equal(await send({kind: 'inspect'}), undefined);
  }
  chrome.runtime.onMessage.emit({kind: 'inspect'}, {url: 'https://site.test'}, () => assert.fail('forged sender'));
  assert.equal(port.sent.length, 0);
});

for (const [name, interrupt] of Object.entries({
  stop: ({send}) => send({kind: 'stop'}),
  'tab switch': ({chrome}) => chrome.tabs.onActivated.emit({windowId: 1, tabId: 7}),
  navigation: ({chrome}) => chrome.tabs.onUpdated.emit(4, {status: 'loading'}),
  'window switch': ({chrome}) => chrome.windows.onFocusChanged.emit(2)
})) test(`cancel pending confirmation on ${name}`, async () => {
  const fixture = setup();
  const {send, port} = fixture;
  const state = await send({kind: 'inspect'});
  const pending = send({kind: 'share', state, code: 'a'.repeat(32), control: true});
  await interrupt(fixture);
  await new Promise(setImmediate);
  assert.equal(port.sent.length, 0);
  assert.equal(await pending, false);
});

test('silent host stays pending, then disconnects without accepting a late welcome', async () => {
  const {send, port, timers} = setup();
  const state = await send({kind: 'inspect'});
  const pending = send({kind: 'share', state, code: 'a'.repeat(32), control: true});
  await new Promise(setImmediate);
  const status = await send({kind: 'inspect'});
  assert.equal(status.pending, true);
  assert.equal(status.shared, false);
  assert.deepEqual([...timers.values()], [10000]);
  const [timeout] = timers.keys();
  timeout();
  await port.onMessage.emit({paired: true});
  assert.equal(await pending, false);
  assert.equal(port.closed, true);
  assert.equal(timers.size, 0);
});

test('successful handshake replaces its timer and stop cleans up', async () => {
  const {send, pair, timers} = setup();
  await pair(false);
  assert.equal(timers.size, 1);
  const [ms] = timers.values();
  assert.ok(ms > 10000 && ms <= 600000);
  assert.equal((await send({kind: 'inspect'})).shared, true);
  await send({kind: 'stop'});
  assert.equal(timers.size, 0);
});

test('stop between tab validation and injection prevents a write', async () => {
  const {send, pair, chrome, port} = setup();
  await pair(true);
  const request = port.onMessage.emit({id: 1, action: 'click', args: {}});
  await Promise.resolve();
  await send({kind: 'stop'});
  await request;
  assert.equal(chrome.scripting.calls, 0);
  assert.equal(port.closed, true);
});

test('read-only is enforced independently by the extension', async () => {
  const {port, pair, chrome} = setup();
  await pair(false);
  await port.onMessage.emit({id: 1, action: 'click', args: {}});
  assert.equal(port.sent.at(-1).error, 'denied');
  assert.equal(chrome.scripting.calls, 0);
  await port.onMessage.emit({id: 2, action: 'page_info', args: {}});
  assert.equal(port.sent.at(-1).result.success, true);
});

for (const [name, change] of Object.entries({
  'switch away and back': ({chrome}) => { for (const tabId of [5, 4]) chrome.tabs.onActivated.emit({windowId: 1, tabId}); },
  'replace tab': ({chrome}) => chrome.tabs.onReplaced.emit(5, 4),
  'navigate': ({chrome}) => chrome.tabs.onUpdated.emit(4, {status: 'loading'}),
  'different window': ({chrome}) => chrome.windows.onFocusChanged.emit(2),
  'cross origin without event': ({tab}) => tab.url = 'https://other.test/a',
  'same URL, different document': ({chrome}) => chrome.scripting.documentId = 'other',
  'user stops': ({send}) => send({kind: 'stop'})
})) test(`grant ends on ${name}`, async () => {
  const fixture = setup();
  await fixture.pair(true);
  const {port} = fixture;
  await port.onMessage.emit({id: 1, action: 'click', args: {}});
  assert.equal(port.sent.at(-1).result.success, true);
  await change(fixture);
  await port.onMessage.emit({id: 2, action: 'page_info', args: {}});
  assert.ok(port.closed);
  assert.equal(port.sent.length, 2);
});

test('isolated page action only uses visible, unique, current targets', () => {
  const {context} = setup();
  const href = 'https://site.test/a';
  const document = {visibilityState: 'visible', title: 'Example'};
  const window = {}; window.top = window;
  class HTMLElement {
    isConnected = true;
    ownerDocument = document;
    innerText = 'Example';
    localName = 'button';
    getClientRects() { return [{}]; }
    getBoundingClientRect() { return {}; }
    getAttribute() { return null; }
    closest() { return this.inForm; }
    matches(value) { return value.startsWith('button,'); }
    click() { this.clicked = true; }
  }
  const button = new HTMLElement();
  document.body = button;
  document.querySelectorAll = selector => selector === '.ambiguous' ? [button, button] : [button];
  Object.assign(context, {document, window, HTMLElement, location: {href}, getComputedStyle: () => ({visibility: 'visible'})});
  const run = (action, args, generation = 'one') => context.runPageAction(href, action, args, generation);
  const ref = run('snapshot', {}).result.elements[0].ref;
  assert.equal(run('click', {selector: '.ambiguous'}).error, 'denied');
  button.inForm = true;
  assert.equal(run('click', {ref}).error, 'denied');
  button.inForm = false;
  assert.equal(button.clicked, undefined);
  assert.ok(run('click', {ref}).result.success && button.clicked);
  assert.equal(run('click', {ref}, 'two').error, 'denied');
  assert.equal(run('evaluate_js', {selector: 'button'}).error, 'denied');
  document.visibilityState = 'hidden';
  assert.equal(run('page_info', {}), null);
  assert.ok(context.runPageAction(href, 'page_info', {}, 'background', true).result.success);
  document.visibilityState = 'visible';
  context.crypto = {getRandomValues(values) { return values; }};
  document.querySelectorAll = () => [button, new HTMLElement()];
  assert.equal(run('snapshot', {max_elements: 2}).error, 'denied');
  assert.equal(run('click', {ref: 'e0'}).error, 'denied');
  assert.equal(run('snapshot', {max_elements: 'bad'}).error, 'denied');
  context.location.href = 'https://other.test/';
  assert.equal(run('click', {selector: 'button'}), null);
});

test('current page capture requires control and the same document throughout',async()=>{
  const {pair,port,chrome,send}=setup();
  let attached=0,detached=0;
  chrome.debugger={async attach(){attached++;},async detach(){detached++;},
    async sendCommand(target,method,params){
      assert.equal(target.tabId,4);
      assert.equal(method,'Page.captureScreenshot');
      assert.equal(params.captureBeyondViewport,false);
      return {data:'pixels'};
    }};
  await pair(false);
  await port.onMessage.emit({id:1,action:'screenshot',args:{}});
  assert.equal(port.sent.at(-1).error,'denied');
  assert.equal(attached,0);
  await send({kind:'stop'});
  const controlled=setup();
  controlled.chrome.debugger=chrome.debugger;
  await controlled.pair(true);
  await controlled.port.onMessage.emit({id:1,action:'screenshot',args:{}});
  assert.equal(controlled.port.sent.at(-1).result.base64_image,'pixels');
  chrome.debugger.sendCommand=async()=>{
    controlled.chrome.scripting.documentId='replacement';
    return {data:'private'};
  };
  await controlled.port.onMessage.emit({id:2,action:'screenshot',args:{}});
  assert.equal(controlled.port.sent.at(-1).error,'denied');
  assert.equal(attached,2);
  assert.equal(detached,2);
});
