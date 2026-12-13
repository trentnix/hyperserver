import {requestFiles} from './file-picker.js';
import {runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull, updateUploadStorage} from './media.js';

// Retain the selected File until the request succeeds or the author chooses
// another file. HTMX owns the multipart request and server feedback.
export function bindSingleFileUpload(section, {input, button, status, apply}) {
  const source = section.querySelector('[data-single-file-upload]');
  const form = input.form;
  const dialog = section.closest('dialog');
  const kind = source.dataset.singleFileUpload;
  const action = source.getAttribute('hx-post');
  const lifetime = new AbortController();
  let file, pending, fallback;
  const connected = () => section.isConnected && !lifetime.signal.aborted;
  const active = () => connected() && dialog.open && section.classList.contains('component-panel-active');
  const clear = () => {
    file = undefined;
    pending?.request.abort();
    fallback?.abort();
  };

  async function upload() {
    if (!file || !active() || form.dataset.uploading || uploadStorageFull(form)) return;
    if (!file.name.toLowerCase().endsWith('.' + kind) || file.size > 33554432) {
      setMediaStatus(status, kind === 'pdf' ? 'Choose a PDF file of at most 32 MiB.' : 'Choose an MP3 file of at most 32 MiB.', true);
      file = undefined;
      return;
    }
    const selected = file;
    const focus = status.contains(document.activeElement) || document.activeElement === button;
    await runFormUpload(form, async () => {
      if (!active() || file !== selected) return;
      setMediaStatus(status, `Uploading ${kind.toUpperCase()}…`);
      try {
        if (window.htmx) {
          await htmx.ajax('POST', action, {source});
          if (!active() || file !== selected) return;
          const result = status.querySelector('[data-file-upload-result]');
          const entry = result?.querySelector('[data-uploaded-file]')?.dataset;
          if (!entry) {
            if (result?.matches('[role="alert"]')) {
              const retry = result.querySelector('[data-upload-retry]');
              if (uploadStorageFull(form)) retry?.remove();
              if (!retry?.isConnected) file = undefined;
              return;
            }
            throw new Error('Unable to confirm the upload.');
          }
          apply([{id: entry.id, label: entry.label, size: Number(entry.size)}]);
        } else {
          const body = new FormData();
          body.append('file', selected);
          fallback = new AbortController();
          const entry = await requestFiles(action, {method: 'POST', body, signal: fallback.signal}, form);
          if (!active() || file !== selected) return;
          apply([entry]);
          setMediaStatus(status, kind === 'pdf' ? 'PDF ready. Save to apply changes.' : 'MP3 uploaded.');
        }
        file = undefined;
      } catch (error) {
        if (!active() || file !== selected) return;
        showUploadFailure(status, error, upload);
        if (uploadStorageFull(form)) {
          status.querySelector('[data-upload-retry]')?.remove();
          file = undefined;
        } else if (!status.querySelector('[data-upload-retry]')) {
          const retry = document.querySelector('#upload-retry-template').content.firstElementChild.cloneNode(true);
          retry.addEventListener('click', upload);
          status.append(' ', retry);
        }
      } finally {
        fallback = undefined;
      }
    });
    if (focus && active() && document.activeElement === document.body) {
      (status.querySelector('a, [data-upload-retry]') || (button.disabled ? null : button))?.focus({preventScroll: true});
    }
  }

  button.addEventListener('click', () => input.click());
  input.addEventListener('change', () => {
    const selected = input.files[0];
    input.value = '';
    if (!selected || form.dataset.uploading) return;
    file = selected;
    void upload();
  });
  status.addEventListener('click', event => {
    if (event.target.closest('[data-file-upload-result] [data-upload-retry]')) void upload();
  });
  dialog.addEventListener('close', () => {
    if (dialog.open || !file) return;
    clear();
    setMediaStatus(status, '');
  });
  source.addEventListener('htmx:config:request', event => {
    const {ctx} = event.detail;
    if (!file || !active() || !form.dataset.uploading) { event.preventDefault(); return; }
    // HTMX collects controls from the surrounding form before adding values.
    ctx.request.body = new FormData();
    ctx.request.body.append('file', file);
  });
  source.addEventListener('htmx:before:request', event => {
    if (!active() || !file || pending) { event.preventDefault(); return; }
    pending = event.detail.ctx;
  });
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (ctx !== pending) return;
    // Quota is form-wide, even when the body cannot be applied to this editor.
    if (connected()) updateUploadStorage(form, ctx.response);
    if (!active() || ctx.request.signal.aborted ||
        !ctx.response.headers.get('Content-Type')?.startsWith('text/html') ||
        !/^<div data-file-upload-result[ >]/.test(ctx.text.trimStart()) ||
        ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget || ctx.hx.reswap || ctx.hx.reselect) {
      event.preventDefault();
      return;
    }
  }, {capture: true, signal: lifetime.signal});
  document.addEventListener('htmx:error', event => {
    if (event.detail.ctx === pending && pending) event.stopImmediatePropagation();
  }, {capture: true, signal: lifetime.signal});
  document.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
    if (ctx !== pending) return;
    pending = undefined;
    if (!section.isConnected) lifetime.abort();
  }, {signal: lifetime.signal});
  source.addEventListener('htmx:before:cleanup', () => {
    clear();
    if (!pending) lifetime.abort();
  });
  return clear;
}
