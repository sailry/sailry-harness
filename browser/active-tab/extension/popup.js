const statusText = document.querySelector('#status');
const form = document.querySelector('form');
const stop = document.querySelector('#stop');
const send = message => chrome.runtime.sendMessage(message);

async function show() {
  form.hidden = stop.hidden = true;
  const state = await send({kind: 'inspect'});
  if (!state?.origin) {
    statusText.textContent = 'Select an ordinary HTTP or HTTPS page and try again.';
    return;
  }
  if (state.pending) {
    statusText.textContent = `Connecting to ${state.origin}…`;
    stop.hidden = false;
    return;
  }
  if (state.shared) {
    statusText.textContent = `Sharing ${state.origin} (${state.control ? 'read and control' : 'read only'})`;
    stop.hidden = false;
    return;
  }
  statusText.textContent = `Share ${state.origin}?`;
  form.hidden = false;
  form.onsubmit = async event => {
    event.preventDefault();
    form.hidden = true;
    statusText.textContent = 'Connecting…';
    const code = form.querySelector('[type=text]').value;
    const control = form.querySelector('[type=checkbox]').checked;
    form.reset();
    stop.hidden = false;
    const ok = await send({kind: 'share', state, code, control}).catch(() => false);
    if (ok) return show();
    stop.hidden = true;
    statusText.textContent = 'Not shared. Check the page, code and native host, then reopen this popup.';
  };
}
stop.onclick = async () => { await send({kind: 'stop'}); window.close(); };
show();
