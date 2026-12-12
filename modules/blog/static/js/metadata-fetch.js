import {focusField, showFieldValidationError} from './forms.js';
import {setMediaStatus} from './media.js';

// HTMX owns request progress and feedback. The editor owns unsaved field values.
export function bindMetadataFetch(section, {url, source, confirmation, parameters, apply, onResponse, retry, failure}) {
  const button = section.querySelector('[data-metadata-fetch]');
  const status = section.querySelector('[data-metadata-status]');
  const dialog = section.closest('dialog');
  const done = dialog.querySelector('[data-component-done]');
  let pending;
  const active = () => button.isConnected && dialog.open && section.classList.contains('component-panel-active');
  const canFetch = () => active() && !pending && !source.form.dataset.uploading && !done.hasAttribute('aria-busy');
  const clear = () => setMediaStatus(status, '');
  const reset = () => {
    const request = pending?.ctx.request;
    pending = undefined;
    request?.abort();
    clear();
  };

  button.addEventListener('htmx:config:request', event => {
    if (!canFetch()) { event.preventDefault(); return; }
    if (!url.validity.valid) {
      event.preventDefault();
      showFieldValidationError(url);
      focusField(url);
      return;
    }
    const {ctx} = event.detail;
    ctx.request.body = new URLSearchParams({url: url.value.trim(), ...parameters?.()});
    ctx.confirm = confirmation()?.title;
  });
  button.addEventListener('htmx:confirm', event => {
    event.preventDefault();
    const {issueRequest, dropRequest} = event.detail;
    if (!canFetch()) { dropRequest(); return; }
    const prompt = confirmation();
    if (!prompt) { issueRequest(); return; }
    const before = source.value;
    window.blogConfirm(prompt, () => {
      if (canFetch() && source.value === before) issueRequest();
      else dropRequest();
    }, dropRequest);
  });
  button.addEventListener('htmx:before:request', event => {
    const {ctx} = event.detail;
    if (!canFetch() || ctx.request.body.get('url') !== url.value.trim()) { event.preventDefault(); return; }
    pending = {ctx, before: source.value};
    clear();
  });
  button.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    // Accept only a settings fragment for the draft that requested it.
    if (ctx !== pending?.ctx || !active() || ctx.request.signal.aborted ||
        !ctx.response.headers.get('Content-Type')?.startsWith('text/html') || !/^<div (?:data-video-details-result )?data-metadata-result[ >]/.test(ctx.text.trimStart()) ||
        ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget || ctx.hx.reswap || ctx.hx.reselect) {
      event.preventDefault();
      return;
    }
    onResponse?.(ctx.response);
    if (source.value !== pending.before) event.preventDefault();
  });
  button.addEventListener('htmx:error', event => event.stopPropagation());
  button.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
    if (ctx !== pending?.ctx) return;
    const changed = source.value !== pending.before;
    pending = undefined;
    if (!active() || ctx.request.signal.aborted && ctx.request.signal.reason !== 'timeout') { clear(); return; }
    if (changed) {
      setMediaStatus(status, 'Your details changed while the request loaded. Fetch again to replace them.');
      return;
    }
    const values = status.querySelector('[data-metadata-values]');
    if (ctx.status === 'swapped' && ctx.response?.status === 200 && values) {
      apply(values.dataset, status);
      return;
    }
    if (ctx.status !== 'swapped' || !status.querySelector('[data-metadata-result][role="alert"]')) {
      setMediaStatus(status, failure, true);
    }
    button.textContent = retry;
  });
  dialog.addEventListener('close', () => { if (pending && !dialog.open) reset(); });
  button.addEventListener('htmx:before:cleanup', reset);
  // Repeated component panels are cloned outside HTMX swaps.
  queueMicrotask(() => { if (button.isConnected) window.htmx?.process(button); });
  return {reset, clear: () => { if (!pending) clear(); }};
}
