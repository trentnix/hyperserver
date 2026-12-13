import {requestFiles} from './file-picker.js';
import {runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull, updateUploadStorage} from './media.js';
import {uploadEditorFragment} from './editor-fragment.js';

// Retain the selected File until the request succeeds or the author chooses
// another file. HTMX owns the multipart request and server feedback.
export function bindSingleFileUpload(section, {input, button, status, apply}) {
  const source = section.querySelector('[data-single-file-upload]');
  const form = input.form;
  const dialog = section.closest('dialog');
  const kind = source.dataset.singleFileUpload;
  let file, fallback;
  const active = () => section.isConnected && dialog.open && section.classList.contains('component-panel-active');
  const clear = () => {
    file = undefined;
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
          const code = await uploadEditorFragment(source, selected, 'file', {
            active: () => active() && file === selected,
            onResponse: response => { if (form.isConnected) updateUploadStorage(form, response); },
            matches: text => /^<div data-file-upload-result[ >]/.test(text)
          });
          if (!active() || file !== selected) return;
          const result = status.querySelector('[data-file-upload-result]');
          const entry = result?.querySelector('[data-uploaded-file]')?.dataset;
          if (code >= 400 && result?.matches('[role="alert"]')) {
            const retry = result.querySelector('[data-upload-retry]');
            if (uploadStorageFull(form)) retry?.remove();
            if (!retry?.isConnected) file = undefined;
            return;
          }
          if (code !== 200 || !entry) throw new Error('Unable to confirm the upload.');
          apply([{id: entry.id, label: entry.label, size: Number(entry.size)}]);
        } else {
          const body = new FormData();
          body.append('file', selected);
          fallback = new AbortController();
          const entry = await requestFiles(source.getAttribute('hx-post'), {method: 'POST', body, signal: fallback.signal}, form);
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
  return clear;
}
