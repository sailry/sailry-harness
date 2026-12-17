const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const vm = require('node:vm');

function fixture() {
  const event = () => {
    const listeners = [];
    return {addListener(fn) { listeners.push(fn); }, emit(...args) { return Promise.all(listeners.map(f => f(...args))); }};
  };
  const foreground = {id:1, windowId:3, active:true, url:'https://site.test/user', status:'complete'};
  const tabs = new Map([[1, foreground]]);
  const ports = [];
  const writes = [];
  const chrome = {
    action: {setBadgeText({text}) { this.badge=text; }},
    permissions: {contains: async () => true, onRemoved:event()},
    runtime: {
      id:'test', getURL:x=>'extension://'+x, onMessage:event(),
      connectNative() {
        const p = {sent:[], onMessage:event(), onDisconnect:event(),
          postMessage(msg) {this.sent.push(msg);}, disconnect() {this.closed=true;}};
        ports.push(p);
        return p;
      }
    },
    windows:{onFocusChanged:event()},
    tabs:{
      onActivated:event(),onUpdated:event(),onRemoved:event(),onDetached:event(),onReplaced:event(),
      query:async()=>[foreground],get:async id=>tabs.get(id),
      create:async options=>{
        assert.equal(options.active,false);
        const tab={...options,id:tabs.size+1,status:'complete'};
        tabs.set(tab.id,tab);
        return tab;
      },
      update:async(id, change)=>{
        assert.notEqual(id,1);
        assert.equal('active' in change,false);
        Object.assign(tabs.get(id),change);
      },
      remove:async id=>{assert.notEqual(id,1);tabs.delete(id);}
    },
    scripting:{async executeScript({target,args}) {
      const tab=tabs.get(target.tabId);
      if (args) {
        assert.equal(args[4],true);
        assert.equal(target.documentIds[0],'doc'+tab.id);
        writes.push({action:args[1],tab:tab.id});
      }
      return [{frameId:0,documentId:'doc'+tab.id,result:args?{result:{success:true}}:tab.url}];
    }}
  };
  const source=file=>fs.readFileSync(path.join(__dirname,'extension',file),'utf8');
  const ctx=vm.createContext({chrome,crypto,URL,setTimeout:()=>1,clearTimeout(){},
    importScripts(...names){ for(const name of names) vm.runInContext(source(name),ctx); }});
  vm.runInContext(source('worker.js'),ctx);
  const popup=(kind,args={})=>new Promise(resolve=>chrome.runtime.onMessage.emit({kind,...args},{id:'test',url:'extension://popup.html'},resolve));
  const authorize=async(control=false,allSites=false)=>{
    const code=crypto.randomBytes(16).toString('hex');
    const paired=popup('background-share',{tabId:1,origin:'https://site.test',control,code,allSites});
    await new Promise(setImmediate);
    const port=ports.at(-1);
    assert.equal(port.sent[0].background,true);
    await port.onMessage.emit({paired:true});
    assert.ok(await paired);
    let id=0;
    const key=(await popup('background-list')).at(-1).key;
    async function call(action,args={}) {
      await port.onMessage.emit({id:++id,action,args});
      return port.sent.at(-1);
    }
    return {call,port,key};
  };
  return {authorize,chrome,tabs,foreground,popup,writes};
}

test('two simultaneous sessions never take over the foreground or another session', async()=>{
  const {authorize,chrome,foreground,tabs,writes,popup}=fixture();
  const a=await authorize(true), b=await authorize(true);
  const url='https://site.test/a';
  const first=(await a.call('navigate',{url})).result.window_handle;
  const second=(await b.call('navigate',{url})).result.window_handle;
  assert.notEqual(first,second);
  assert.equal((await a.call('switch_window',{handle:second})).error,'denied');
  assert.equal((await a.call('switch_window',{handle:1})).error,'denied');
  await a.call('new_tab',{url});
  assert.equal((await a.call('list_windows')).result.count,2);
  await chrome.tabs.onActivated.emit({windowId:3,tabId:8});
  await chrome.windows.onFocusChanged.emit(4);
  assert.ok((await a.call('switch_window',{handle:first})).result.success);
  await a.call('navigate',{url:'https://site.test/change'});
  await a.call('click',{ref:'e1'});
  assert.deepEqual(writes,[{action:'click',tab:2}]);
  assert.equal(tabs.get(3).url,url);
  assert.equal(foreground.url,'https://site.test/user');
  await popup('background-stop',{key:a.key});
  assert.ok(a.port.closed);
  assert.ok((await b.call('snapshot')).result.success);
  await chrome.tabs.onDetached.emit(3);
  assert.equal((await b.call('list_windows')).result.count,0);
});

test('site, control and revocation checks also apply after redirects',async()=>{
  const {authorize,tabs,foreground,popup,writes,chrome}=fixture();
  const {call,key,port}=await authorize();
  for(const url of ['file:///tmp/local','https://name@site.test','https://site.test:8443','http://site.test','https://other.test']) {
    assert.equal((await call('navigate',{url})).error,'site');
  }
  assert.equal(tabs.size,1);
  await call('navigate',{url:'https://site.test/'});
  for(const action of ['click','type','get_cookies','evaluate_js','new_tab','close_window']) {
    assert.equal((await call(action,{})).error,'denied');
  }
  tabs.get(2).url='https://other.test/redirect';
  assert.equal((await call('snapshot')).error,'site');
  assert.equal(writes.length,0);
  const add=()=>popup('background-add',{key,origin:'https://other.test',tabId:1});
  assert.equal(await add(),false);
  foreground.url='https://other.test/';
  assert.equal(await add(),true);
  assert.ok((await call('snapshot')).result.success);
  chrome.permissions.contains=async()=>false;
  assert.equal((await call('snapshot')).error,'site');
  assert.equal(await popup('background-remove',{key,origin:'https://other.test'}),true);
  assert.equal(await popup('background-remove',{key,origin:'https://site.test'}),true);
  assert.ok(port.closed);
});

test('stopping during a permission check prevents an in-flight write',async()=>{
  const {authorize,chrome,popup,writes}=fixture();
  const {call,key,port}=await authorize(true);
  await call('navigate',{url:'https://site.test/'});
  let release;
  chrome.permissions.contains=()=>new Promise(resolve=>{release=resolve;});
  const busy=call('click',{ref:'e1'});
  await new Promise(setImmediate);
  await popup('background-stop',{key});
  release(true);
  await busy;
  assert.ok(port.closed);
  assert.equal(writes.length,0);
});

test('full capture stays in the owned inactive tab and detaches after export', async()=>{
  const {authorize,chrome,foreground,tabs}=fixture();
  const {call}=await authorize(true);
  await call('navigate',{url:'https://site.test/page'});
  const events=[];
  chrome.debugger={
    async attach(target,v){events.push(['attach',target.tabId,v]);},
    async detach(target){events.push(['detach',target.tabId]);},
    async sendCommand(target,method,p){
      events.push([method,target.tabId]);
      if(method==='Page.getLayoutMetrics') return {cssContentSize:{width:640,height:2300}};
      if(method==='Page.captureScreenshot'){
        assert.equal(p.captureBeyondViewport,true);
        assert.equal(p.clip.height,2300);
        assert.equal(p.format,'png');
        return {data:'png'};
      }
      assert.equal(method,'Page.printToPDF');
      assert.equal(p.landscape,true);
      return {data:'pdf'};
    }
  };
  assert.equal((await call('screenshot',{full_page:true,tabId:1})).result.base64_image,'png');
  assert.equal((await call('print_to_pdf',{landscape:true})).result.pdf_base64,'pdf');
  assert.deepEqual(events,[['attach',2,'1.3'],['Page.getLayoutMetrics',2],['Page.captureScreenshot',2],
    ['detach',2],['attach',2,'1.3'],['Page.printToPDF',2],['detach',2]]);
  assert.equal(foreground.active,true);
  assert.equal(tabs.get(2).active,false);
});

test('a new document or a failed capture never returns pixels and releases the debugger',async()=>{
  const {authorize,chrome,tabs}=fixture();
  const {call}=await authorize(true);
  await call('navigate',{url:'https://site.test/page'});
  let detached=0;
  chrome.debugger={async attach(){}, async detach(){detached++;},
    async sendCommand(){
      tabs.get(2).url='https://other.test/';
      return {data:'private'};
    }};
  assert.equal((await call('screenshot',{})).error,'denied');
  assert.equal((await call('screenshot',{})).error,'site');
  tabs.get(2).url='https://site.test/page';
  chrome.debugger.sendCommand=async()=>{throw Error('closed');};
  assert.equal((await call('screenshot',{})).error,'capture');
  assert.equal(detached,2);
});

test('stop revokes a pending debugger capture before its reply',async()=>{
  const {authorize,chrome,popup}=fixture();
  const {call,key,port}=await authorize(true);
  await call('navigate',{url:'https://site.test/page'});
  let finish,detached=0;
  chrome.debugger={async attach(){},async detach(){detached++;},
    sendCommand(){return new Promise(resolve=>{finish=resolve;});}};
  const pending=call('screenshot',{});
  await new Promise(setImmediate);
  await popup('background-stop',{key});
  assert.equal(detached,1);
  finish({data:'private'});
  await pending;
  assert.equal(port.sent.length,2);
  assert.equal(detached,1);
});

test('all websites works across navigations, redirects and owned tabs only',async()=>{
  const {authorize,chrome,tabs,popup,writes}=fixture();
  const a=await authorize(true,true), b=await authorize(true);
  assert.ok((await a.call('navigate',{url:'https://one.test/'})).result.success);
  tabs.get(2).url='https://two.test/path';
  assert.ok((await a.call('click',{ref:'e2'})).result.success);
  assert.ok((await a.call('new_tab',{url:'http://three.test:8080/'})).result.success);
  assert.equal((await a.call('switch_window',{handle:1})).error,'denied');
  assert.equal((await b.call('navigate',{url:'https://one.test/'})).error,'site');
  for(const url of ['file:///tmp/local','https://name@site.test','chrome://settings/','javascript:void(0)']) {
    assert.equal((await a.call('navigate',{url})).error,'site');
  }
  assert.deepEqual(writes,[{action:'click',tab:2}]);
  await chrome.permissions.onRemoved.emit({origins:['https://*/*']});
  assert.equal((await popup('background-list'))[0].allSites,false);
  assert.equal((await a.call('click',{ref:'e3'})).error,'site');
  assert.equal(writes.length,1);
});

test('a blocked site exposes only its origin and a matching grant never replays actions', async()=>{
  const {authorize,chrome,popup,tabs}=fixture();
  const {call,key}=await authorize(true);
  const url='https://blocked.test:8080/pay?secret=1#hash';
  assert.equal((await call('navigate',{url})).error,'site');
  assert.equal(chrome.action.badge,'!');
  const [item]=await popup('background-list');
  assert.equal(item.blocked,'https://blocked.test:8080');
  assert.equal(await popup('background-allow',{key,origin:'https://blocked.test'}),false);
  chrome.permissions.contains=async()=>false;
  assert.equal(await popup('background-allow',{key,origin:item.blocked}),false);
  assert.equal(await popup('background-scope',{key}),false);
  chrome.permissions.contains=async()=>true;
  assert.equal(await popup('background-allow',{key,origin:item.blocked}),true);
  assert.equal(chrome.action.badge,'1');
  assert.equal(tabs.size,1);
  assert.ok((await call('navigate',{url})).result.success);
  tabs.get(2).url=undefined;
  assert.equal((await call('snapshot')).error,'site');
  assert.equal((await popup('background-list'))[0].blocked,true);
  assert.ok(await popup('background-scope',{key}));
  assert.equal(chrome.action.badge,'1');
  assert.ok((await call('navigate',{url:'https://another.test/'})).result.success);
});

test('a stale permission check cannot broaden a stopped connection', async()=>{
  const {authorize,chrome,popup}=fixture();
  const {key}=await authorize(true);
  let release;
  chrome.permissions.contains=()=>new Promise(resolve=>{release=resolve;});
  const allow=popup('background-scope',{key});
  await popup('background-stop',{key});
  release(true);
  assert.equal(await allow,false);
  assert.equal(chrome.action.badge,'');
});
