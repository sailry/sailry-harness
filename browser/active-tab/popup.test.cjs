const {test} = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');

const source = fs.readFileSync(path.join(__dirname, 'extension/popup.js'), 'utf8');
const page = {code:'a'.repeat(32), background:false};
const tabs = {code:'b'.repeat(32), background:true};

async function popup(requests, overrides = {}) {
  const element = () => ({
    dataset:{}, children:[],
    append(child) { this.children.push(child); },
    replaceChildren() { this.children = []; },
    querySelectorAll() { return this.children; }
  });
  const elements = new Map(['#actions','.status','h1','p'].map(key=>[key,element()]));
  const document = {createElement:element, querySelector:key=>elements.get(key)};
  const tab = {id:17, url:'https://docs.example/a', ...overrides.tab};
  const calls = [], sessions = overrides.sessions || [];
  let allSites = !!overrides.allSites;
  let active = {id:17, href:tab.url, documentId:'document', ...overrides.active};
  const chrome = {
    tabs:{query:async()=>[tab]},
    i18n:{getUILanguage:()=> 'en'},
    permissions:{
      contains:async value=>value.origins.length===2 ? allSites : allSites || !overrides.prompt,
      request:async value=>{
        calls.push({kind:'permission',...value});
        if (overrides.deny) return false;
        if (value.origins.length===2) allSites=true;
        return true;
      },
      remove:async value=>{calls.push({kind:'revoke',...value});allSites=false;return true;}
    },
    runtime:{
      onMessage:{addListener(){}},
      sendNativeMessage:async (name,value)=>{
        assert.equal(name,'com.sailry.tab');
        assert.equal(value.discover,true);
        calls.push({kind:'discover'});
        return requests;
      },
      sendMessage:async msg=>{
        if (msg.kind==='inspect') return active;
        if (msg.kind==='background-list') return [...sessions];
        calls.push(msg);
        if (msg.kind==='share') active = {shared:true,origin:'https://docs.example', control:msg.control};
        if (msg.kind==='stop') active = undefined;
        if (msg.kind==='background-share') sessions.push({key:'own',sites:[msg.origin],control:msg.control,allSites:msg.allSites});
        return true;
      }
    }
  };
  await vm.runInNewContext(source,{chrome,document,URL,paintScene(){}});
  return {calls,buttons:()=>elements.get('#actions').children, status:()=>elements.get('.status').textContent};
}

test('toolbar click connects a single current-page request and stop never re-pairs',async()=>{
  const {calls,buttons,status}=await popup([page]);
  assert.equal(status(),'Connected');
  assert.equal(calls[1].kind,'share');
  assert.equal(calls[1].control,true);
  assert.equal(buttons().length,1);
  await buttons()[0].onclick();
  assert.deepEqual(calls.map(msg=>msg.kind),['discover','share','stop']);
  assert.equal(status(),'Ready');
  assert.equal(buttons()[0].textContent,'Allow all websites');
});

test('only the intended background origin is paired, prompting on first use',async()=>{
  for (const prompt of [false,true]) {
    const {calls,buttons}=await popup([tabs],{prompt});
    if (prompt) {
      assert.equal(calls.length,1);
      await buttons()[1].onclick();
      assert.equal(calls[1].origins[0],'https://docs.example/*');
    }
    assert.equal(calls.at(-1).kind,'background-share');
    assert.equal(calls.at(-1).tabId,17);
    assert.equal(calls.at(-1).origin,'https://docs.example');
    assert.equal(calls.at(-1).control,true);
  }
  const denied=await popup([tabs],{prompt:true,deny:true});
  await denied.buttons()[0].onclick();
  assert.deepEqual(denied.calls.map(msg=>msg.kind),['discover','permission']);
});

test('multiple pending requests never auto-select the first conversation',async()=>{
  const {calls,buttons}=await popup([page,tabs]);
  assert.equal(calls.length,1);
  assert.equal(buttons().length,2);
  assert.ok(buttons().every(b=>!b.textContent.includes(page.code)));
  await buttons()[1].onclick();
  assert.equal(calls.at(-1).code,tabs.code);
});

test('idle, restricted, private, changed or already shared pages do not auto-pair',async()=>{
  for (const args of [
    [[],{}],[[page],{tab:{incognito:true}}],[[tabs],{tab:{url:'chrome://extensions'}}],
    [[page],{active:{id:19}}],[[page],{active:{href:'https://docs.example/b'}}],
    [[tabs],{active:{shared:true,origin:'https://docs.example',documentId:null}}]
  ]) {
    assert.deepEqual((await popup(...args)).calls.map(msg=>msg.kind),['discover']);
  }
});

test('all websites requires a click, works before pairing, and can be revoked',async()=>{
  const {buttons,calls,status}=await popup([]);
  assert.deepEqual(calls.map(msg=>msg.kind),['discover']);
  await buttons()[0].onclick();
  assert.deepEqual([...calls[1].origins],['https://*/*','http://*/*']);
  assert.equal(status(),'All websites allowed');
  await buttons()[0].onclick();
  assert.equal(calls.at(-1).kind,'revoke');
  assert.equal(status(),'Ready');
});

test('the broad grant is reused on later connections without another prompt',async()=>{
  for(const saved of [false,true]){
    const {buttons,calls}=await popup([tabs],{prompt:true,allSites:saved});
    if (!saved) {
      assert.equal(buttons()[0].textContent,'Allow all websites');
      await buttons()[0].onclick();
    }
    assert.equal(calls.filter(c=>c.kind==='permission').length,saved?0:1);
    assert.equal(calls.at(-1).kind,'background-share');
    assert.equal(calls.at(-1).allSites,true);
  }
});

test('a blocked session can add just the pending origin or opt into all sites',async()=>{
  for(const broad of [false,true]){
    const {buttons,calls,status}=await popup([],{sessions:[{key:'k',sites:['https://docs.example'],blocked:'https://next.test'}]});
    assert.equal(status(),'Access needed');
    await buttons()[Number(broad)].onclick();
    assert.equal(calls[1].origins.length,broad?2:1);
    assert.equal(calls.at(-1).kind,broad?'background-scope':'background-allow');
    assert.equal(calls.at(-1).key,'k');
  }
});
