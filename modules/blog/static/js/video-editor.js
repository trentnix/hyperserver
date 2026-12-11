import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {focusField, markField, showFieldValidationError} from './forms.js';
import {setMediaStatus} from './media.js';

const initialized = new WeakSet();

function validSource(value) {
  return value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).every(key => ['url', 'title', 'caption'].includes(key) && typeof value[key] === 'string');
}

function initialize(root) {
  for (const section of root.querySelectorAll('[data-video-editor]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const controls = section.querySelector('[data-video-controls]');
    const label = section.querySelector('[data-video-source-label]');
    const status = section.querySelector('[data-video-status]');
    const fields = [...controls.querySelectorAll('[data-video-field]')];
    const [url, title, caption] = fields;
    const fetchButton = section.querySelector('[data-video-fetch]');
    const form = source.form;
    const dialog = section.closest('dialog');
    const done = dialog.querySelector('[data-component-done]');
    let pending;
    const active = () => dialog.open && section.classList.contains('component-panel-active');
    const canFetch = () => active() && !pending && !form.dataset.uploading && !done.hasAttribute('aria-busy');
    const labelFetch = () => { fetchButton.textContent = title.value || caption.value ? 'Refresh details' : 'Fetch details'; };

    function cancelFetch() {
      const request = pending?.ctx.request;
      pending = undefined;
      request?.abort();
    }

    function serialize() {
      const value = Object.fromEntries(fields.map(input => [input.dataset.videoField, input.value]));
      source.value = Object.values(value).some(text => text.trim()) ? JSON.stringify(value) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function read() {
      cancelFetch();
      let value;
      try {
        value = source.value.trim() ? JSON.parse(source.value) : {};
        if (!validSource(value)) throw new Error();
      } catch {
        source.hidden = label.hidden = false;
        controls.hidden = controls.disabled = true;
        setMediaStatus(status, 'The video source is invalid. Correct it before saving.', true);
        return;
      }
      for (const field of fields) field.value = value[field.dataset.videoField] || '';
      labelFetch();
      source.hidden = label.hidden = true;
      controls.hidden = false;
      controls.disabled = section.hidden;
      setMediaStatus(status, '');
    }

    fetchButton.addEventListener('click', () => {
      if (!window.htmx || !canFetch()) return;
      if (!url.validity.valid) {
        showFieldValidationError(url);
        focusField(url);
        return;
      }
      const before = source.value;
      const fetchDetails = () => {
        if (source.value === before) htmx.trigger(fetchButton, 'video:fetch');
      };
      if (title.value.trim() || caption.value.trim()) {
        window.blogConfirm({title: 'Replace video details?', message: 'Fetching again replaces the title and caption when the source provides them.', action: 'Replace details', cancel: 'Keep editing'}, fetchDetails);
      } else fetchDetails();
    });
    fetchButton.addEventListener('htmx:config:request', event => {
      if (!canFetch() || !url.validity.valid) { event.preventDefault(); return; }
      event.detail.ctx.request.body = new URLSearchParams({url: url.value.trim()});
    });
    fetchButton.addEventListener('htmx:before:request', event => {
      const {ctx} = event.detail;
      if (!canFetch() || ctx.request.body.get('url') !== url.value.trim()) { event.preventDefault(); return; }
      pending = {ctx, before: source.value};
      setMediaStatus(status, '');
    });
    fetchButton.addEventListener('htmx:after:request', event => {
      const {ctx} = event.detail;
      // Accept only this editor's response, never a whole page or a stale result.
      if (ctx !== pending?.ctx || !active() || source.value !== pending.before || ctx.request.signal.aborted ||
          !ctx.response.headers.get('Content-Type')?.startsWith('text/html') || !/^<div data-video-details-result[ >]/.test(ctx.text.trimStart()) ||
          ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget || ctx.hx.reswap || ctx.hx.reselect) event.preventDefault();
    });
    fetchButton.addEventListener('htmx:error', event => event.stopPropagation());
    fetchButton.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
      if (ctx !== pending?.ctx) return;
      const changed = source.value !== pending.before;
      pending = undefined;
      if (!active() || ctx.request.signal.aborted && ctx.request.signal.reason !== 'timeout') { setMediaStatus(status, ''); return; }
      if (changed) {
        setMediaStatus(status, 'Your details changed while the request loaded. Fetch again to replace them.');
        return;
      }
      const values = status.querySelector('[data-video-details-values]');
      if (ctx.status === 'swapped' && ctx.response?.status === 200 && values) {
        if (values.dataset.title) title.value = values.dataset.title;
        if (values.dataset.caption) caption.value = values.dataset.caption;
        serialize();
        labelFetch();
        return;
      }
      if (ctx.status !== 'swapped' || !status.querySelector('[data-video-details-result][role="alert"]')) {
        setMediaStatus(status, 'Unable to fetch video details. Try again or enter them yourself.', true);
      }
      fetchButton.textContent = 'Retry details';
    });
    for (const field of fields) {
      field.addEventListener('input', () => {
        if (!pending) setMediaStatus(status, '');
        markField(field, false);
        serialize();
        labelFetch();
      });
    }
    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => title.value,
      normalize: value => jsonComponentValue(value, {strings: ['title', 'caption']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy; read(); },
      focus: () => (source.hidden ? fields[0] : source).focus()
    });
    dialog.addEventListener('close', () => {
      if (pending && !dialog.open) { cancelFetch(); setMediaStatus(status, ''); }
    });
    fetchButton.addEventListener('htmx:before:cleanup', cancelFetch);
    // Repeated component panels are cloned outside HTMX swaps.
    queueMicrotask(() => { if (fetchButton.isConnected) window.htmx?.process(fetchButton); });
    read();
  }
}

initializeComponentPanels(initialize);
