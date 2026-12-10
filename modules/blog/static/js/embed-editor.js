import {componentElement, initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {focusField, markField, showFieldValidationError} from './forms.js';
import {refreshCompactMarkdownEditors} from './markdown-editor.js';

const initialized = new WeakSet();

function initialize(root) {
  for (const section of root.querySelectorAll('[data-embed-editor]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const label = section.querySelector('[data-embed-source-label]');
    const fields = section.querySelector('[data-component-fields]');
    const url = componentElement(section, 'embed-url');
    const title = componentElement(section, 'embed-title');
    const description = componentElement(section, 'embed-description');
    const button = fields.querySelector('[data-embed-preview-button]');
    const preview = componentElement(section, 'embed-editor-preview');
    const status = preview.querySelector('[data-embed-preview-status]');
    const content = preview.querySelector('[data-embed-preview-content]');
    const inputs = {url, title, description};
    const fieldErrors = Object.fromEntries(Object.entries(inputs).map(([key, input]) => ['embed.' + key, input]));
    const errorID = source.id + '-component-error';
    let errorField;
    let pending;

    function hidePreview() {
      pending?.request.abort();
      pending = null;
      preview.hidden = true;
      content.replaceChildren();
      status.textContent = '';
      button.setAttribute('aria-expanded', 'false');
      button.textContent = 'Preview embed';
    }

    function updatePreviewTitle() {
      const frame = content.querySelector('iframe');
      if (!frame) return;
      frame.title = title.value.trim() || 'Embed preview';
      const frameDocument = frame.contentDocument;
      const inner = frameDocument?.querySelector('iframe');
      if (inner) {
        frameDocument.title = frame.title;
        inner.title = frame.title;
      }
    }

    function validateFields() {
      url.setCustomValidity(url.value && !/^https:\/\//i.test(url.value) ? 'Enter an HTTPS embed URL.' : '');
      title.setCustomValidity(title.value && !title.value.trim() ? 'Enter an embed title.' : '');
    }

    function syncError() {
      if (errorField?.dataset.errorDescription === errorID) markField(errorField, false);
      errorField = null;
      if (!source.hidden || source.getAttribute('aria-invalid') !== 'true') return;
      const summary = document.getElementById(source.dataset.errorDescription);
      const names = summary?.querySelector('[data-error-fields]')?.dataset.errorFields.split(' ') ?? [];
      errorField = fieldErrors[names.find(name => Object.hasOwn(fieldErrors, name))];
      if (errorField) markField(errorField, true, errorID);
    }

    function read() {
      hidePreview();
      let valid = false;
      try {
        const value = source.value.trim() ? JSON.parse(source.value) : {};
        if (value && typeof value === 'object' && !Array.isArray(value) &&
            Object.entries(value).every(([key, text]) => Object.hasOwn(inputs, key) && typeof text === 'string')) {
          for (const [key, input] of Object.entries(inputs)) input.value = value[key] ?? '';
          valid = true;
        }
      } catch {
        // Leave unfamiliar source visible so the author can correct it.
      }
      source.hidden = label.hidden = valid;
      fields.hidden = !valid;
      fields.disabled = !valid || section.hidden;
      refreshCompactMarkdownEditors(section);
      validateFields();
      syncError();
    }

    fields.addEventListener('input', event => {
      if (!Object.values(inputs).includes(event.target)) return;
      if (event.target.hasAttribute('aria-invalid')) markField(event.target, false);
      validateFields();
      const value = {url: url.value, title: title.value, description: description.value.trim() ? description.value : ''};
      source.value = value.url.trim() || value.title.trim() || value.description ? JSON.stringify(value) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
      if (event.target === url) hidePreview();
      else if (event.target === title) updatePreviewTitle();
    });
    button.addEventListener('htmx:config:request', event => {
      if (!preview.hidden && (pending || content.firstElementChild && !content.querySelector('[data-embed-preview-sign-in]'))) {
        event.preventDefault();
        hidePreview();
        return;
      }
      for (const field of [url, title]) {
        if (field.validity.valid) continue;
        event.preventDefault();
        showFieldValidationError(field);
        focusField(field);
        return;
      }
      // Preview only the destination and title, not the surrounding post form.
      event.detail.ctx.request.body = new URLSearchParams({url: url.value.trim(), title: title.value.trim()});
    });
    button.addEventListener('htmx:before:request', event => {
      pending = event.detail.ctx;
      content.replaceChildren();
      preview.hidden = false;
      button.setAttribute('aria-expanded', 'true');
      button.textContent = 'Hide preview';
      status.textContent = 'Checking embed…';
    });
    button.addEventListener('htmx:after:request', event => {
      const {ctx} = event.detail;
      // Do not swap a stale response, login page, or unrelated error.
      if (ctx !== pending || ctx.request.signal.aborted || ![200, 401, 403, 422].includes(ctx.response.status) ||
          !ctx.response.headers.get('Content-Type')?.startsWith('text/html') ||
          !ctx.text.trimStart().startsWith('<div data-embed-preview-result>') ||
          ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget) event.preventDefault();
    });
    button.addEventListener('htmx:error', event => event.stopPropagation());
    button.addEventListener('htmx:finally:request', event => {
      const {ctx} = event.detail;
      if (ctx !== pending) return;
      pending = null;
      const result = content.querySelector('[data-embed-preview-result]');
      if (!result) {
        status.textContent = 'Unable to check the embed. Try again.';
        button.textContent = 'Retry preview';
        return;
      }
      status.textContent = '';
      if (result.querySelector('[data-embed-preview-sign-in]')) {
        button.textContent = 'Retry preview';
        return;
      }
      const error = result.querySelector('[data-embed-preview-field]');
      const fieldName = error?.dataset.embedPreviewField;
      if (Object.hasOwn(fieldErrors, fieldName)) {
        const field = fieldErrors[fieldName];
        const message = error.textContent;
        // Keep a title edited while checking, even if the submitted title failed.
        if (field === title && title.value.trim() !== new URLSearchParams(ctx.request.body).get('title')) {
          hidePreview();
          return;
        }
        hidePreview();
        field.setCustomValidity(message);
        showFieldValidationError(field);
        focusField(field);
      } else updatePreviewTitle();
    });
    content.addEventListener('load', event => {
      if (event.target.matches('iframe')) updatePreviewTitle();
    }, true);
    button.addEventListener('htmx:before:cleanup', hidePreview);
    source.addEventListener('change', read);
    source.addEventListener('blog:field-validation', syncError);
    registerComponent(section, {
      label: () => title.value,
      normalize: value => jsonComponentValue(value, {strings: ['description']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: value => { source.value = value; read(); },
      focus: () => focusField(source.hidden ? errorField || url : source)
    });
    // Repeated component panels are cloned locally, outside HTMX swaps.
    queueMicrotask(() => { if (section.isConnected) window.htmx?.process(button); });
    read();
  }
}

initializeComponentPanels(initialize);
