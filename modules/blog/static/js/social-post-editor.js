import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {markField} from './forms.js';
import './media.js';

const initialized = new WeakSet();
const imageID = /^[a-f0-9]{64}\.(png|jpeg|gif)$/;
const cardSelector = '.social-post-component, .x-post-component';

function initialize(root) {
  for (const section of root.querySelectorAll('[data-social-post-editor]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const name = section.dataset.socialPostName;
    const label = section.querySelector('[data-social-post-source-label]');
    const controls = section.querySelector('[data-social-post-controls]');
    const fields = [...controls.querySelectorAll('[data-social-post-field]')];
    const error = section.querySelector('[data-social-post-error]');
    const picker = controls.querySelector('[data-image-picker]');
    const url = fields.find(field => field.dataset.socialPostField === 'url');
    const description = fields.find(field => field.dataset.socialPostField === 'description');
    const livePreview = controls.querySelector('[data-social-post-live-preview]');
    const previewContent = livePreview.querySelector('[data-social-post-preview-content]');
    const previewStatus = livePreview.querySelector('[data-social-post-preview-status]');
    const retry = livePreview.querySelector('[data-social-post-preview-retry]');
    const lifetime = new AbortController();
    let request, previewKey = '';

    function clearPreview() {
      request?.request.abort();
      request = undefined;
      previewKey = '';
      // Release provider observers, timers, and requests before replacing a card.
      previewContent.firstElementChild?.dispatchEvent(new CustomEvent('htmx:before:cleanup', {bubbles: true}));
      previewContent.replaceChildren();
      livePreview.hidden = retry.hidden = true;
      previewStatus.textContent = '';
    }

    function updateDescription() {
      const card = previewContent.querySelector(cardSelector);
      if (!card) return;
      let text = card.querySelector('.social-post-description, .x-post-description');
      if (!description.value) { text?.remove(); return; }
      if (!text) {
        text = document.createElement('p');
        text.className = card.classList.contains('x-post-component') ? 'x-post-description' : 'social-post-description';
        card.prepend(text);
      }
      text.textContent = description.value;
    }

    function loadPreview(force = false) {
      if (!window.htmx || !section.isConnected || section.hidden || controls.disabled || !url.value.trim() || !url.validity.valid) return;
      const value = {url: url.value.trim(), imageID: picker.querySelector('[data-image-value]').value};
      const key = JSON.stringify(value);
      if (force || key !== previewKey) htmx.trigger(previewContent, 'social-preview:load', {key});
    }

    previewContent.addEventListener('htmx:config:request', event => {
      const {ctx} = event.detail;
      // Do not send the surrounding post form or the local description.
      ctx.request.body = new URLSearchParams({socialPost: ctx.sourceEvent.detail.key});
    });
    previewContent.addEventListener('htmx:before:request', event => {
      const {ctx} = event.detail;
      const retrying = document.activeElement === retry;
      clearPreview();
      previewKey = ctx.sourceEvent.detail.key;
      request = ctx;
      livePreview.hidden = false;
      previewStatus.textContent = 'Loading preview…';
      if (retrying) livePreview.focus({preventScroll: true});
    });
    previewContent.addEventListener('htmx:after:request', event => {
      const {ctx} = event.detail;
      const body = ctx.text.trimStart();
      const card = ctx.response.status === 200 && /^<section class="(?:social-post|x-post)-component"/.test(body);
      const feedback = [401, 403, 503].includes(ctx.response.status) && body.startsWith('<p data-social-post-preview-feedback ');
      // Swap only the card or scoped feedback for the current URL.
      if (ctx !== request || ctx.request.signal.aborted || !(card || feedback) ||
          !ctx.response.headers.get('Content-Type')?.startsWith('text/html') ||
          ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget) event.preventDefault();
    });
    previewContent.addEventListener('htmx:error', event => event.stopPropagation());
    previewContent.addEventListener('htmx:finally:request', event => {
      const {ctx} = event.detail;
      if (ctx !== request) return;
      request = undefined;
      if (previewContent.querySelector(cardSelector)) {
        updateDescription();
        previewStatus.textContent = '';
        return;
      }
      retry.hidden = false;
      if (previewContent.querySelector('[data-social-post-preview-feedback]')) {
        previewStatus.textContent = '';
        return;
      }
      const validation = ctx.response?.status === 422 && ctx.response.headers.get('Content-Type')?.startsWith('text/plain');
      previewStatus.textContent = ctx.request.signal.reason === 'timeout' ? 'The preview timed out. Try again.' :
        (validation && ctx.text?.trim()) || 'Unable to load the preview. Try again.';
    });

    function preview() {
      const id = picker.querySelector('[data-image-value]').value;
      const image = picker.querySelector('[data-image-preview]');
      picker.querySelector('[data-social-post-preview]').hidden = !id;
      image.hidden = !id;
      if (id) image.src = '/images/' + id + '?variant=thumbnail';
      else image.removeAttribute('src');
      picker.querySelector('[data-image-reset]').disabled = Boolean(source.form.dataset.uploading) || !id;
      picker.querySelector('[data-image-reset]').hidden = !id;
    }

    function read() {
      clearPreview();
      let value;
      try {
        value = source.value.trim() ? JSON.parse(source.value) : {};
        if (!value || typeof value !== 'object' || Array.isArray(value) || !Object.keys(value).every(key => ['url', 'description', 'imageID'].includes(key) && typeof value[key] === 'string') || value.imageID && !imageID.test(value.imageID)) throw new Error();
      } catch {
        source.hidden = label.hidden = false;
        controls.hidden = controls.disabled = true;
        error.hidden = false;
        error.textContent = 'The ' + name + ' post source is invalid. Correct it before saving.';
        return;
      }
      for (const field of fields) field.value = value[field.dataset.socialPostField] || '';
      source.hidden = label.hidden = true;
      controls.hidden = false;
      controls.disabled = section.hidden;
      error.hidden = true;
      error.textContent = '';
      preview();
      // Recovery can reveal a component after its source change has bubbled.
      queueMicrotask(() => loadPreview());
    }

    for (const field of fields) {
      field.addEventListener('input', () => {
        markField(field, false);
        const value = Object.fromEntries(fields.map(input => [input.dataset.socialPostField, input.value]));
        source.value = Object.values(value).some(text => text.trim()) ? JSON.stringify(value) : '';
        source.dispatchEvent(new Event('input', {bubbles: true}));
        preview();
        if (field === url) clearPreview();
        else if (field === description) updateDescription();
        else loadPreview();
      });
    }
    source.addEventListener('change', read);
    source.form.addEventListener('blog:uploads-finished', preview);
    url.addEventListener('blur', () => loadPreview());
    retry.addEventListener('click', () => loadPreview(true));
    window.addEventListener('pagehide', clearPreview, {signal: lifetime.signal});
    window.addEventListener('pageshow', () => loadPreview(), {signal: lifetime.signal});
    previewContent.addEventListener('htmx:before:cleanup', event => {
      if (event.target !== previewContent) return;
      request?.request.abort();
      request = undefined;
      lifetime.abort();
    });
    registerComponent(section, {
      label: () => url.value.replace(/^https?:\/\/(?:www\.)?/i, ''),
      normalize: value => jsonComponentValue(value, {strings: ['description', 'imageID']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy; read(); },
      focus: () => (source.hidden ? fields[0] : source).focus()
    });
    // Repeated component panels are cloned locally, outside HTMX swaps.
    queueMicrotask(() => { if (section.isConnected) window.htmx?.process(previewContent); });
    read();
  }
}

initializeComponentPanels(initialize);
