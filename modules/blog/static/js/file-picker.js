import {showUploadFailure, setMediaStatus, updateUploadStorage} from './media.js';
import {allowEditorFragment, watchEditorRequest} from './editor-fragment.js';

const validID = /^[a-f0-9]{64}\.(pdf|zip|txt|mp3)$/;
export const sizeLabel = size => size >= 1048576 ? (size / 1048576).toFixed(1) + ' MiB' : size >= 1024 ? (size / 1024).toFixed(1) + ' KiB' : size + ' B';

export async function requestFiles(path, options, form) {
  let response;
  try { response = await fetch(path, {...options, redirect: 'error'}); }
  catch { throw Object.assign(new Error('Unable to reach the server. Try again.'), {status: 0}); }
  if (form) updateUploadStorage(form, response);
  if (response.status === 401) throw Object.assign(new Error('Sign in again to upload or choose files.'), {code: 'authentication_required'});
  const invalid = () => Object.assign(new Error('Unable to read the file response. Try again.'), {status: response.status, code: 'invalid_response'});
  if (!(response.headers.get('Content-Type') || '').includes('application/json')) throw invalid();
  let result;
  try { result = await response.json(); } catch { throw invalid(); }
  if (!response.ok) throw Object.assign(new Error(result?.error || 'Unable to load files.'), {code: result?.code, status: response.status});
  return result;
}

export function validEntry(entry) {
  return entry && validID.test(entry.id) && typeof entry.label === 'string' && entry.label.trim() && [...entry.label].length <= 240 &&
    (entry.description === undefined || typeof entry.description === 'string' && [...entry.description].length <= 1000) &&
    (entry.hideDownload === undefined || typeof entry.hideDownload === 'boolean') && Number.isSafeInteger(entry.size) && entry.size >= 0 && entry.size <= 33554432;
}

// HTMX owns searching and HTML results. Choices remain local until the editor
// accepts them, so searches and failed requests cannot discard unsaved edits.
export function openFileLibrary(existing, add, status, form, {maxFiles, extension}) {
  if (!window.htmx) {
    setMediaStatus(status, 'Library browsing is unavailable. Reload the editor to try again.', true);
    return;
  }
  if (document.querySelector('.download-library')) return;
  const single = Boolean(extension);
  const kind = extension?.toUpperCase();
  const opener = document.activeElement;
  const replacing = single && existing.length > 0;
  const template = form.querySelector('[data-file-picker-template]');
  const dialog = template?.content.firstElementChild?.cloneNode(true);
  if (!dialog) {
    setMediaStatus(status, 'The file library could not open. Reload the editor and try again.', true);
    return;
  }
  const filters = dialog.querySelector('#file-library-search');
  const search = filters.querySelector('[type=search]');
  const results = dialog.querySelector('#file-library-results');
  const feedback = dialog.querySelector('[data-file-status]');
  const count = dialog.querySelector('[data-file-selection]');
  const retry = dialog.querySelector('[data-upload-retry]');
  const confirm = dialog.querySelector('[data-file-confirm]');
  const singleAction = replacing ? `Replace ${kind}` : `Use ${kind}`;
  if (single) {
    dialog.querySelector('h2').textContent = extension === 'mp3' ? 'Choose an MP3' : 'Choose a PDF';
    filters.querySelector('[data-file-search-label]').textContent = `Search ${kind} files`;
  }
  filters.elements.extension.value = extension || '';
  const events = new AbortController();
  const selected = new Map();
  const room = single ? 1 : maxFiles - existing.length;
  const requests = new Set();
  let request;

  // The previous results stay visible during a search and on failure.
  function syncPagination() {
    const current = results.querySelector('[data-file-results]')?.dataset.fileQuery === search.value.trim();
    for (const button of results.querySelectorAll('button[name=page]')) button.disabled = !current;
    if (!current) retry.value = '1';
    return current;
  }
  search.addEventListener('input', syncPagination);

  function updateChoices() {
    confirm.disabled = !selected.size;
    confirm.textContent = single ? singleAction : selected.size ? `Add ${selected.size} ${selected.size === 1 ? 'file' : 'files'}` : 'Add files';
    if (single) {
      const file = selected.values().next().value;
      count.textContent = file ? file.label : `No ${kind} selected`;
      count.title = file?.label || '';
    } else {
      count.textContent = `${selected.size} ${selected.size === 1 ? 'file' : 'files'} selected`;
    }
    for (const check of results.querySelectorAll('input[name=download-library-choice]')) {
      check.disabled = existing.some(entry => entry.id === check.value);
      check.checked = selected.has(check.value);
      if (check.disabled) check.closest('label').querySelector('small').textContent = single ? `Current ${kind}` : 'Already added';
    }
  }
  results.addEventListener('change', event => {
    const check = event.target.closest('input[name=download-library-choice]');
    if (!check || check.disabled) return;
    if (single) selected.clear();
    if (check.checked && selected.size >= room) {
      check.checked = false;
      setMediaStatus(feedback, `This component can hold ${maxFiles} files. Deselect a file to choose another.`);
      return;
    }
    if (check.checked) selected.set(check.value, {id: check.value, label: check.dataset.fileLabel, size: Number(check.dataset.fileSize)});
    else selected.delete(check.value);
    updateChoices();
  });
  confirm.addEventListener('click', () => {
    if (!form.isConnected || form.dataset.uploading || !selected.size) return;
    try {
      add([...selected.values()]);
      dialog.close();
      setMediaStatus(status, single ? `${kind} selected.` : 'Files added. Save to apply changes.');
    } catch (error) { setMediaStatus(feedback, error.message, true); }
  });
  dialog.addEventListener('htmx:before:request', event => {
    if (!dialog.open || !form.isConnected) { event.preventDefault(); return; }
    request = event.detail.ctx;
    watchEditorRequest(request);
    requests.add(request);
    if (document.activeElement === retry) search.focus({preventScroll: true});
    retry.hidden = true;
    results.setAttribute('aria-busy', 'true');
    setMediaStatus(feedback, 'Loading files…');
  });
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (!requests.has(ctx)) return;
    const accepted = allowEditorFragment(event, ctx === request && dialog.open && form.isConnected, (html, code) =>
      code === 200 ? /^<div data-file-results[ >]/.test(html) : code >= 400 && /^<div data-file-picker-error[ >]/.test(html));
    if (accepted && ctx.response.status >= 400) ctx.target = feedback;
  }, {capture: true, signal: events.signal});
  document.addEventListener('htmx:error', event => {
    if (requests.has(event.detail.ctx)) event.stopImmediatePropagation();
  }, {capture: true, signal: events.signal});
  document.addEventListener('htmx:finally:request', event => {
    const {ctx} = event.detail;
    if (!requests.delete(ctx)) return;
    if (!dialog.open && requests.size === 0) events.abort();
    if (ctx !== request || !dialog.open) return;
    request = undefined;
    results.removeAttribute('aria-busy');
    const loaded = ctx.status === 'swapped' && ctx.target === results;
    if (loaded) {
      updateChoices();
      setMediaStatus(feedback, '');
    } else if (ctx.status !== 'swapped' || ctx.target !== feedback) {
      showRequestFailure(ctx);
    }
    const submitter = ctx.sourceEvent?.submitter;
    retry.hidden = loaded;
    retry.value = loaded ? '1' : submitter?.value || '1';
    if (syncPagination() && submitter?.name === 'page') {
      dialog.querySelector('.download-library-body').scrollTop = 0;
      (loaded ? search : retry).focus();
    }
  }, {signal: events.signal});

  function showRequestFailure(ctx) {
    const error = new Error('Unable to load files. Try again.');
    if (ctx.response?.status === 401) {
      error.message = 'Sign in again to choose files.';
      error.code = 'authentication_required';
    } else if (ctx.response?.status === 403) {
      error.message = 'Your account cannot choose files.';
      try {
        const failure = JSON.parse(ctx.text);
        error.message = failure.error || error.message;
        error.code = failure.code;
      } catch { /* Keep the safe fallback for non-JSON failures. */ }
    }
    showUploadFailure(feedback, error, null, 'Your edits and selections are unchanged.');
  }

  document.addEventListener('htmx:before:swap', event => {
    const candidate = event.detail.ctx.target;
    const target = typeof candidate === 'string' ? document.querySelector(candidate) : candidate;
    if (target?.contains(form)) dialog.close();
  }, {signal: events.signal});
  document.addEventListener('htmx:after:swap', () => {
    if (!form.isConnected) dialog.close();
  }, {signal: events.signal});
  dialog.addEventListener('close', () => {
    if (!requests.size) events.abort();
    for (const {request} of requests) request.abort();
    dialog.remove();
    if (opener?.isConnected) opener.focus({preventScroll: true});
  }, {once: true});
  updateChoices();
  document.body.append(dialog);
  dialog.showModal();
  search.focus({preventScroll: true});
  htmx.process(dialog);
}
