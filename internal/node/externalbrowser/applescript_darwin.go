//go:build darwin

package externalbrowser

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	appleScriptProbeTimeout = 800 * time.Millisecond
	appleScriptRunTimeout   = 15 * time.Second
)

var appleScriptBrowserApps = []string{
	"Google Chrome",
	"Google Chrome Canary",
	"Microsoft Edge",
	"Brave Browser",
	"Arc",
	"Chromium",
}

// appleScriptSession drives a background tab inside an already-running macOS
// Chromium browser via osascript without ever activating the browser window or
// disturbing the user's active tab.
type appleScriptSession struct {
	app         string
	clock       clockwork.Clock
	windowID    string
	tabID       string
	ownedTabs   map[string]bool
	closingOnce sync.Once
	runScript   func(ctx context.Context, script string, args ...string) (string, error)
}

func execOsaScript(ctx context.Context, script string, args ...string) (string, error) {
	cmdArgs := make([]string, 0, len(args)+3)
	cmdArgs = append(cmdArgs, "-e", script)
	if len(args) > 0 {
		cmdArgs = append(cmdArgs, "--")
		cmdArgs = append(cmdArgs, args...)
	}
	cmd := exec.CommandContext(ctx, "osascript", cmdArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("osascript: %s", msg)
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

// probeAppleScriptBrowser returns the first running macOS Chromium browser
// that has at least one window. Test JavaScript only on our own new tab.
func probeAppleScriptBrowser(ctx context.Context) string {
	const script = `on run argv
	set appName to item 1 of argv
	if application appName is not running then
		return ""
	end if
	tell application appName
		if (count of windows) = 0 then
			return ""
		end if
		return appName
	end tell
end run`
	for _, app := range appleScriptBrowserApps {
		probeCtx, cancel := context.WithTimeout(ctx, appleScriptProbeTimeout)
		out, err := execOsaScript(probeCtx, script, app)
		cancel()
		if err == nil && strings.TrimSpace(out) == app {
			return app
		}
	}
	return ""
}

func startAppleScriptSession(ctx context.Context, app string, clock clockwork.Clock) (*appleScriptSession, error) {
	if clock == nil {
		clock = clockwork.NewRealClock()
	}
	as := &appleScriptSession{
		app:       app,
		clock:     clock,
		ownedTabs: map[string]bool{},
		runScript: execOsaScript,
	}
	winID, tabID, err := as.createBackgroundTab(ctx)
	if err != nil {
		return nil, err
	}
	as.windowID = winID
	as.tabID = tabID
	as.ownedTabs[winID+":"+tabID] = true
	if _, err := as.evalJS(ctx, `function(){return true;}`, nil); err != nil {
		as.close()
		return nil, err
	}
	return as, nil
}

func (as *appleScriptSession) createBackgroundTab(ctx context.Context) (string, string, error) {
	const script = `on run argv
	set appName to item 1 of argv
	tell application appName
		if (count of windows) = 0 then
			make new window
		end if
		set w to front window
		set origIdx to active tab index of w
		set newTab to make new tab at end of tabs of w with properties {URL:"about:blank"}
		set wId to (id of w) as text
		set tId to (id of newTab) as text
		try
			set active tab index of w to origIdx
		end try
		return wId & ":" & tId
	end tell
end run`
	callCtx, cancel := context.WithTimeout(ctx, appleScriptRunTimeout)
	defer cancel()
	out, err := as.runScript(callCtx, script, as.app)
	if err != nil {
		return "", "", unavailable("failed to open background tab in " + as.app + ": " + err.Error())
	}
	parts := strings.SplitN(strings.TrimSpace(out), ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", unavailable("unexpected tab handle from " + as.app + ": " + out)
	}
	return parts[0], parts[1], nil
}

func (as *appleScriptSession) close() {
	as.closingOnce.Do(func() {
		const script = `on run argv
	set appName to item 1 of argv
	set targetWin to item 2 of argv
	set targetTab to item 3 of argv
	if application appName is not running then
		return
	end if
	tell application appName
		repeat with w in windows
			if ((id of w) as text) is targetWin then
				repeat with t in tabs of w
					if ((id of t) as text) is targetTab then
						close t
						return
					end if
				end repeat
			end if
		end repeat
	end tell
end run`
		for key := range as.ownedTabs {
			parts := strings.SplitN(key, ":", 2)
			if len(parts) != 2 {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = as.runScript(ctx, script, as.app, parts[0], parts[1])
			cancel()
		}
	})
}

func (as *appleScriptSession) evalJS(ctx context.Context, fnExpr string, arg any) (any, error) {
	js, err := wrapAppleScriptJS(fnExpr, arg)
	if err != nil {
		return nil, err
	}
	const script = `on run argv
	set appName to item 1 of argv
	set targetWin to item 2 of argv
	set targetTab to item 3 of argv
	set jsCode to item 4 of argv
	tell application appName
		repeat with w in windows
			if ((id of w) as text) is targetWin then
				repeat with t in tabs of w
					if ((id of t) as text) is targetTab then
						return execute t javascript jsCode
					end if
				end repeat
			end if
		end repeat
		error "no such browser tab"
	end tell
end run`
	callCtx, cancel := context.WithTimeout(ctx, appleScriptRunTimeout)
	defer cancel()
	raw, err := as.runScript(callCtx, script, as.app, as.windowID, as.tabID, js)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	return decodeAppleScriptJS(raw)
}

func (as *appleScriptSession) setTabURL(ctx context.Context, address string) error {
	const script = `on run argv
	set appName to item 1 of argv
	set targetWin to item 2 of argv
	set targetTab to item 3 of argv
	set targetURL to item 4 of argv
	tell application appName
		repeat with w in windows
			if ((id of w) as text) is targetWin then
				repeat with t in tabs of w
					if ((id of t) as text) is targetTab then
						set URL of t to targetURL
						return "ok"
					end if
				end repeat
			end if
		end repeat
		error "no such browser tab"
	end tell
end run`
	callCtx, cancel := context.WithTimeout(ctx, appleScriptRunTimeout)
	defer cancel()
	_, err := as.runScript(callCtx, script, as.app, as.windowID, as.tabID, address)
	return err
}

func (as *appleScriptSession) waitReady(ctx context.Context, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		val, err := as.evalJS(ctx, `function(){return document.readyState;}`, nil)
		if err == nil {
			if state, ok := val.(string); ok && (state == "interactive" || state == "complete") {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (as *appleScriptSession) pageMeta(ctx context.Context) (string, string) {
	val, err := as.evalJS(ctx, `function(){return {url:location.href,title:document.title};}`, nil)
	if err != nil {
		return "", ""
	}
	m, _ := val.(map[string]any)
	u, _ := m["url"].(string)
	t, _ := m["title"].(string)
	return u, t
}

func (as *appleScriptSession) execute(ctx context.Context, action protocol.ExternalBrowserAction, arguments map[string]any) (map[string]any, error) {
	switch action {
	case protocol.ExternalBrowserActionNavigate:
		address, err := required(arguments, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(address)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "about") {
			return nil, invalid("url must use http:// or https://")
		}
		if err := as.setTabURL(ctx, address); err != nil {
			return nil, unavailable("Navigation failed: " + err.Error())
		}
		as.waitReady(ctx, pageTimeout)
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionBack:
		if _, err := as.evalJS(ctx, `function(){history.back();return true;}`, nil); err != nil {
			return nil, err
		}
		as.waitReady(ctx, 5*time.Second)
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionForward:
		if _, err := as.evalJS(ctx, `function(){history.forward();return true;}`, nil); err != nil {
			return nil, err
		}
		as.waitReady(ctx, 5*time.Second)
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionRefresh:
		if _, err := as.evalJS(ctx, `function(){location.reload();return true;}`, nil); err != nil {
			return nil, err
		}
		as.waitReady(ctx, pageTimeout)
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionSnapshot:
		val, err := as.evalJS(ctx, snapshotScript, map[string]any{
			"viewport_only": boolean(arguments, "viewport_only", false),
			"max_elements":  integer(arguments, "max_elements", 100),
		})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		if res == nil {
			return nil, unavailable("Snapshot returned empty result")
		}
		return res, nil

	case protocol.ExternalBrowserActionClick,
		protocol.ExternalBrowserActionDoubleClick,
		protocol.ExternalBrowserActionRightClick,
		protocol.ExternalBrowserActionHover,
		protocol.ExternalBrowserActionFocus:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el)throw new Error('Element not found: '+a.selector);
el.scrollIntoView({block:'center',inline:'center'});
if(a.action==='focus'){el.focus();return {success:true};}
if(a.action==='hover'){el.dispatchEvent(new MouseEvent('mouseover',{bubbles:true,cancelable:true}));el.dispatchEvent(new MouseEvent('mouseenter',{bubbles:false}));return {success:true};}
if(a.action==='right_click'){el.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,button:2}));return {success:true};}
if(a.action==='double_click'){el.click();el.dispatchEvent(new MouseEvent('dblclick',{bubbles:true,cancelable:true}));return {success:true};}
el.focus();
el.click();
return {success:true,url:location.href,title:document.title};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel, "action": string(action)})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionType:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		text, err := required(arguments, "text")
		if err != nil {
			return nil, err
		}
		clearFirst := boolean(arguments, "clear", true)
		submit := boolean(arguments, "submit", false)
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el)throw new Error('Element not found: '+a.selector);
el.scrollIntoView({block:'center',inline:'center'});
el.focus();
if(el.isContentEditable){
  if(a.clear)el.textContent='';
  el.textContent=(a.clear?'':(el.textContent||''))+a.text;
  el.dispatchEvent(new InputEvent('input',{bubbles:true,data:a.text}));
}else{
  const proto=el.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;
  const desc=Object.getOwnPropertyDescriptor(proto,'value');
  const next=(a.clear?'':String(el.value||''))+a.text;
  if(desc&&desc.set)desc.set.call(el,next);else el.value=next;
  el.dispatchEvent(new Event('input',{bubbles:true}));
  el.dispatchEvent(new Event('change',{bubbles:true}));
}
if(a.submit){
  el.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',code:'Enter',keyCode:13,bubbles:true}));
  el.dispatchEvent(new KeyboardEvent('keyup',{key:'Enter',code:'Enter',keyCode:13,bubbles:true}));
  if(el.form&&el.form.requestSubmit)el.form.requestSubmit();
}
return {success:true};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel, "text": text, "clear": clearFirst, "submit": submit})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionClear:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el)throw new Error('Element not found: '+a.selector);
el.focus();
if(el.isContentEditable){el.textContent='';}else{el.value='';}
el.dispatchEvent(new Event('input',{bubbles:true}));
el.dispatchEvent(new Event('change',{bubbles:true}));
return {success:true};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionSelect:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		value, _ := argument[string](arguments, "value")
		label, _ := argument[string](arguments, "label")
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el||el.tagName!=='SELECT')throw new Error('Select element not found: '+a.selector);
let matched=false;
for(const opt of el.options){
  if((a.value&&opt.value===a.value)||(a.label&&opt.label===a.label)){
    opt.selected=true;matched=true;break;
  }
}
if(!matched)throw new Error('Option not found');
el.dispatchEvent(new Event('change',{bubbles:true}));
return {success:true,value:el.value};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel, "value": value, "label": label})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionPressKey:
		key, err := required(arguments, "key")
		if err != nil {
			return nil, err
		}
		const fn = `function(a){
const t=document.activeElement||document.body||document.documentElement;
t.dispatchEvent(new KeyboardEvent('keydown',{key:a.key,bubbles:true,cancelable:true}));
t.dispatchEvent(new KeyboardEvent('keyup',{key:a.key,bubbles:true,cancelable:true}));
return {success:true,key:a.key};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"key": key})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionScroll:
		dx := integer(arguments, "x", 0)
		dy := integer(arguments, "y", 500)
		sel, _ := elementSelector(arguments)
		const fn = `function(a){
if(a.selector){
  const el=document.querySelector(a.selector);
  if(!el)throw new Error('Element not found: '+a.selector);
  el.scrollIntoView({block:'center',inline:'center'});
}else{
  window.scrollBy(a.x,a.y);
}
return {success:true,scroll_x:window.scrollX,scroll_y:window.scrollY};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel, "x": dx, "y": dy})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionExtractText:
		sel, _ := elementSelector(arguments)
		const fn = `function(a){
const el=a.selector?document.querySelector(a.selector):document.body;
if(!el)throw new Error('Element not found');
return {success:true,text:(el.innerText||el.textContent||'').slice(0,20000)};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionExtractAttribute:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		attr, err := required(arguments, "attribute")
		if err != nil {
			return nil, err
		}
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el)throw new Error('Element not found');
return {success:true,value:el.getAttribute(a.attr)};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel, "attr": attr})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionExtractLinks:
		const fn = `function(){
const links=Array.from(document.querySelectorAll('a[href]')).slice(0,200).map(a=>({text:(a.innerText||'').trim().slice(0,120),href:a.href}));
return {success:true,links,count:links.length};
}`
		val, err := as.evalJS(ctx, fn, nil)
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionElementState:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		const fn = `function(a){
const el=document.querySelector(a.selector);
if(!el)return {success:true,exists:false};
const r=el.getBoundingClientRect();
const s=getComputedStyle(el);
return {success:true,exists:true,visible:r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none',enabled:!el.disabled,checked:!!el.checked,text:(el.innerText||'').slice(0,500)};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"selector": sel})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionPageInfo:
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionPageSource:
		val, err := as.evalJS(ctx, `function(){return {success:true,html:(document.documentElement?document.documentElement.outerHTML:'').slice(0,40000)};}`, nil)
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionEvaluateJs:
		script, err := required(arguments, "script")
		if err != nil {
			return nil, err
		}
		fn := fmt.Sprintf(`function(){return (function(){%s})();}`, script)
		val, err := as.evalJS(ctx, fn, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "result": val}, nil

	case protocol.ExternalBrowserActionWait:
		ms := integer(arguments, "milliseconds", 1000)
		if ms < 0 {
			ms = 0
		}
		if time.Duration(ms)*time.Millisecond > waitLimit {
			ms = int64(waitLimit / time.Millisecond)
		}
		select {
		case <-ctx.Done():
			return nil, fault(protocol.ErrorCodeCancelled, "wait cancelled")
		case <-time.After(time.Duration(ms) * time.Millisecond):
			return map[string]any{"success": true, "waited_ms": ms}, nil
		}

	case protocol.ExternalBrowserActionWaitForPageLoad:
		as.waitReady(ctx, waitLimit)
		u, title := as.pageMeta(ctx)
		return map[string]any{"success": true, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionWaitForElement:
		sel, err := elementSelector(arguments)
		if err != nil {
			return nil, err
		}
		deadline := time.Now().Add(waitLimit)
		for time.Now().Before(deadline) {
			val, err := as.evalJS(ctx, `function(a){return !!document.querySelector(a.selector);}`, map[string]any{"selector": sel})
			if err == nil && val == true {
				return map[string]any{"success": true, "found": true}, nil
			}
			select {
			case <-ctx.Done():
				return nil, fault(protocol.ErrorCodeCancelled, "wait cancelled")
			case <-time.After(200 * time.Millisecond):
			}
		}
		return nil, unavailable("Timed out waiting for element: " + sel)

	case protocol.ExternalBrowserActionWaitForText:
		text, err := required(arguments, "text")
		if err != nil {
			return nil, err
		}
		deadline := time.Now().Add(waitLimit)
		for time.Now().Before(deadline) {
			val, err := as.evalJS(ctx, `function(a){return ((document.body&&document.body.innerText)||'').includes(a.text);}`, map[string]any{"text": text})
			if err == nil && val == true {
				return map[string]any{"success": true, "found": true}, nil
			}
			select {
			case <-ctx.Done():
				return nil, fault(protocol.ErrorCodeCancelled, "wait cancelled")
			case <-time.After(200 * time.Millisecond):
			}
		}
		return nil, unavailable("Timed out waiting for text")

	case protocol.ExternalBrowserActionGetCookies,
		protocol.ExternalBrowserActionGetCookie,
		protocol.ExternalBrowserActionAddCookie,
		protocol.ExternalBrowserActionDeleteCookie,
		protocol.ExternalBrowserActionDeleteAllCookies:
		name, _ := argument[string](arguments, "name")
		value, _ := argument[string](arguments, "value")
		const fn = `function(a){
const parse=()=>document.cookie?document.cookie.split(';').map(s=>{const i=s.indexOf('=');return i<0?{name:s.trim(),value:''}:{name:s.slice(0,i).trim(),value:s.slice(i+1).trim()};}):[];
if(a.action==='get_cookies')return {success:true,cookies:parse()};
if(a.action==='get_cookie'){const c=parse().find(x=>x.name===a.name);return {success:true,cookie:c||null};}
if(a.action==='add_cookie'){document.cookie=a.name+'='+a.value+'; path=/';return {success:true};}
if(a.action==='delete_cookie'){document.cookie=a.name+'=; Max-Age=0; path=/';return {success:true};}
if(a.action==='delete_all_cookies'){for(const c of parse())document.cookie=c.name+'=; Max-Age=0; path=/';return {success:true};}
return {success:true};
}`
		val, err := as.evalJS(ctx, fn, map[string]any{"action": string(action), "name": name, "value": value})
		if err != nil {
			return nil, err
		}
		res, _ := val.(map[string]any)
		return res, nil

	case protocol.ExternalBrowserActionListWindows:
		const script = `on run argv
	set appName to item 1 of argv
	tell application appName
		set out to ""
		repeat with w in windows
			set wId to (id of w) as text
			repeat with t in tabs of w
				set handle to wId & ":" & ((id of t) as text)
				if argv contains handle then set out to out & handle & linefeed
			end repeat
		end repeat
		return out
	end tell
end run`
		callCtx, cancel := context.WithTimeout(ctx, appleScriptRunTimeout)
		defer cancel()
		args := []string{as.app}
		for key := range as.ownedTabs {
			args = append(args, key)
		}
		raw, err := as.runScript(callCtx, script, args...)
		if err != nil {
			return nil, unavailable(err.Error())
		}
		var windows []map[string]any
		currentHandle := as.windowID + ":" + as.tabID
		for _, handle := range strings.Split(strings.TrimSpace(raw), "\n") {
			if as.ownedTabs[handle] {
				windows = append(windows, map[string]any{"handle": handle, "current": handle == currentHandle})
			}
		}
		return map[string]any{"success": true, "windows": windows, "current": currentHandle}, nil

	case protocol.ExternalBrowserActionNewTab, protocol.ExternalBrowserActionNewWindow:
		winID, tabID, err := as.createBackgroundTab(ctx)
		if err != nil {
			return nil, err
		}
		as.windowID = winID
		as.tabID = tabID
		as.ownedTabs[winID+":"+tabID] = true
		return map[string]any{"success": true, "handle": winID + ":" + tabID}, nil

	case protocol.ExternalBrowserActionSwitchWindow:
		handle, err := required(arguments, "handle")
		if err != nil {
			return nil, err
		}
		if !as.ownedTabs[handle] {
			return nil, fault(protocol.ErrorCodePermissionDenied, "only this session's own AppleScript tabs can be selected")
		}
		parts := strings.SplitN(handle, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, invalid("invalid window handle: " + handle)
		}
		previousWindow, previousTab := as.windowID, as.tabID
		as.windowID, as.tabID = parts[0], parts[1]
		u, title := as.pageMeta(ctx)
		if u == "" {
			as.windowID, as.tabID = previousWindow, previousTab
			return nil, unavailable("selected session tab is no longer available")
		}
		return map[string]any{"success": true, "handle": handle, "url": u, "title": title}, nil

	case protocol.ExternalBrowserActionCloseWindow:
		handle := as.windowID + ":" + as.tabID
		if !as.ownedTabs[handle] {
			return nil, unavailable("refusing to close a pre-existing user browser tab")
		}
		const script = `on run argv
	set appName to item 1 of argv
	set targetWin to item 2 of argv
	set targetTab to item 3 of argv
	tell application appName
		repeat with w in windows
			if ((id of w) as text) is targetWin then
				repeat with t in tabs of w
					if ((id of t) as text) is targetTab then
						close t
						return "ok"
					end if
				end repeat
			end if
		end repeat
	end tell
end run`
		callCtx, cancel := context.WithTimeout(ctx, appleScriptRunTimeout)
		defer cancel()
		_, _ = as.runScript(callCtx, script, as.app, as.windowID, as.tabID)
		delete(as.ownedTabs, handle)
		// Require an explicit selection before the next page operation.
		as.windowID, as.tabID = "", ""
		return map[string]any{"success": true, "remaining": strconv.Itoa(len(as.ownedTabs))}, nil

	default:
		return nil, unavailable(fmt.Sprintf("action %q requires Chrome CDP remote debugging (enable chrome://inspect/#remote-debugging)", action))
	}
}
