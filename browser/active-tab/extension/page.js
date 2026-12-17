// Serialized by executeScript. No evaluated code, page globals or subframes.
function runPageAction(href, action, args, generation, background = false) {
  const valid = () => window.top === window && (background || document.visibilityState === 'visible') && location.href === href;
  if (!valid()) return null;
  const denied = {error: 'denied'};
  const visible = el => {
    if (!el?.isConnected || el.ownerDocument !== document || !el.getClientRects().length) return false;
    if (el.checkVisibility && !el.checkVisibility({checkOpacity: true, checkVisibilityCSS: true})) return false;
    const style = getComputedStyle(el);
    return style.visibility === 'visible' && style.display !== 'none' && style.opacity !== '0';
  };
  const text = el => (el.innerText || '').slice(0, 16000);
  const meta = () => ({success: true, url: href.slice(0, 4096), title: document.title.slice(0, 512)});
  // Isolated-world references point to actual nodes, not attributes that page
  // JavaScript could move to a different target. Never reuse a stale reference.
  if (globalThis.sailryTabRefs?.generation !== generation) {
    globalThis.sailryTabRefs = {generation, refs: new Map()};
  }
  const {refs} = globalThis.sailryTabRefs;
  try {
    if (action === 'page_info') return {result: meta()};
    if (action === 'snapshot') {
      refs.clear();
      const elements = [];
      const limit = Math.ceil(Math.max(1, Math.min(120, args.max_elements || 100)));
      if (!Number.isFinite(limit)) return denied;
      // One random batch per snapshot. Never let a collision retarget a reference.
      const tokens = crypto.getRandomValues(new Uint32Array(limit));
      for (const el of document.querySelectorAll('a[href],button,input,textarea,select,[role=button]')) {
        if (!visible(el) || el.matches('input[type=password],input[type=file]')) continue;
        if (args.viewport_only) {
          const rect = el.getBoundingClientRect();
          if (rect.bottom <= 0 || rect.right <= 0 || rect.left >= innerWidth || rect.top >= innerHeight) continue;
        }
        const ref = 'e' + tokens[elements.length];
        if (refs.has(ref)) {
          refs.clear();
          return denied;
        }
        refs.set(ref, new WeakRef(el));
        elements.push({ref, tag: el.localName, text: text(el).slice(0, 120), label: (el.getAttribute('aria-label') || '').slice(0, 120)});
        if (elements.length >= limit) break;
      }
      return {result: {...meta(), text: text(document.body), elements}};
    }
    if (action === 'scroll' && !args.ref && !args.selector) {
      const amount = Math.abs(Number(args.amount ?? 500));
      if (args.direction === 'top') window.scrollTo(0, 0);
      else if (args.direction === 'bottom') window.scrollTo(0, document.documentElement.scrollHeight);
      else window.scrollBy(0, args.direction === 'up' ? -amount : amount);
      return {result: {success: true}};
    }
    let el;
    if (args.ref) el = refs.get(args.ref)?.deref();
    else if (args.selector) {
      const matches = document.querySelectorAll(args.selector);
      if (matches.length !== 1) return denied;
      el = matches[0];
    } else if (action === 'extract_text') el = document.body;
    if (!valid() || !visible(el) || !(el instanceof HTMLElement)) return denied;
    if (action === 'extract_text') return {result: {success: true, text: text(el)}};
    if (action === 'scroll') el.scrollIntoView({block: 'center'});
    else if (action === 'click') {
      // The worker checks the destination before navigating its own tab.
      if (background && el.matches('a[href]') && !el.hasAttribute('download')) {
        return {follow: el.href};
      }
      // No forms, file pickers, frame targets or implicit submissions.
      if (el.closest('a,form,label') || el.matches(':disabled') ||
          !el.matches('button,input[type=checkbox],input[type=radio],[role=button]') ||
          el.matches('input:not([type=checkbox]):not([type=radio]),select,textarea') || el.form) return denied;
      el.click();
    } else if (action === 'type' || action === 'clear') {
      if (!el.matches('textarea,input:not([type]),input[type=text],input[type=search]') ||
          el.matches(':disabled') || el.readOnly || args.submit || args.press_enter ||
          (action === 'type' && typeof args.text !== 'string')) return denied;
      const setter = Object.getOwnPropertyDescriptor(el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype, 'value').set;
      const prefix = args.clear_first === false || args.clear === false ? el.value : '';
      setter.call(el, action === 'clear' ? '' : prefix + args.text);
      el.dispatchEvent(new Event('input', {bubbles: true}));
    } else return denied;
    return valid() ? {result: {success: true}} : null;
  } catch {
    return denied;
  }
}
