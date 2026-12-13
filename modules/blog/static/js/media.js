// A separate native dialog keeps the current editor and its unsaved writing intact.
// HTMX owns browsing and selection requests. Choices apply to the unsaved editor.
export function openMediaLibrary(select, {multiple = false, excluded = [], limit = 50} = {}) {
  if (!window.htmx || document.querySelector('.media-browser')) return;
  const opener = document.activeElement;
  const dialog = document.querySelector('#media-browser-template').content.firstElementChild.cloneNode(true);
  const results = dialog.querySelector('[data-media-results]');
  const browseStatus = dialog.querySelector('[data-media-browse-status]');
  const status = dialog.querySelector('[data-media-choice-status]');
  const selection = new AbortController();
  const requests = new Set();
  const choices = new Map();
  const excludedIDs = new Set(excluded.map(path => path.split('/').pop()));
  let count;
  let limitNote;
  let confirm;
  let confirming;
  let focusedChoice;
  let review;
  let reviewList;
  let reviewToggle;
  let clearSelection;
  let showingSelected = false;
  let browseScroll = 0;
  if (multiple) {
    dialog.classList.add('media-browser-multiple');
    results.setAttribute('hx-get', '/media?pick=1');
    status.id = 'album-selection-status';
    dialog.querySelector('h2').textContent = 'Choose album photos';
    const controls = document.querySelector('#media-selection-template').content.cloneNode(true);
    count = controls.querySelector('[data-media-selection-count]');
    limitNote = controls.querySelector('.media-selection-limit');
    review = controls.querySelector('.media-selection-review');
    const heading = review.querySelector('h3');
    reviewList = review.querySelector('.media-grid');
    reviewToggle = controls.querySelector('[data-media-show-selected]');
    clearSelection = controls.querySelector('[data-media-clear-selection]');
    confirm = controls.querySelector('[data-media-add-selected]');
    dialog.querySelector('.media-browser-layout').append(controls);
    reviewToggle.addEventListener('click', () => {
      if (confirming) return;
      if (!showingSelected) browseScroll = results.scrollTop;
      showingSelected = !showingSelected;
      results.hidden = showingSelected;
      review.hidden = !showingSelected;
      updateChoices();
      if (showingSelected) { review.scrollTop = 0; heading.focus({preventScroll: true}); }
      else results.scrollTop = browseScroll;
    });
    clearSelection.addEventListener('click', () => {
      if (confirming) return;
      choices.clear();
      showingSelected = false;
      results.hidden = false;
      review.hidden = true;
      updateChoices();
      setMediaStatus(status, '');
      (results.querySelector('[data-media-select]:not(:disabled)') || dialog.querySelector('[data-close-dialog]')).focus();
    });
  }
  let browsing;
  let filtering = false;
  function renderSelectionReview() {
    const focused = reviewList.contains(document.activeElement) ? document.activeElement.closest('[data-media-select]') : null;
    const focusedIndex = focused ? [...reviewList.children].indexOf(focused.closest('li')) : -1;
    reviewList.replaceChildren(...[...choices].map(([id, name]) => {
      const item = document.querySelector('#media-selected-photo-template').content.firstElementChild.cloneNode(true);
      const button = item.querySelector('[data-media-select]');
      button.dataset.mediaSelect = id;
      button.setAttribute('aria-label', 'Remove ' + name + ' from selection');
      button.disabled = Boolean(confirming);
      const image = item.querySelector('img');
      image.src = '/images/' + id + '?variant=thumbnail';
      const filename = item.querySelector('.media-filename');
      filename.textContent = name;
      filename.title = name;
      return item;
    }));
    if (focusedIndex >= 0) {
      const same = [...reviewList.querySelectorAll('[data-media-select]')].find(button => button.dataset.mediaSelect === focused.dataset.mediaSelect);
      (same || reviewList.children[Math.min(focusedIndex, reviewList.children.length - 1)]?.querySelector('button') || reviewToggle).focus({preventScroll: true});
    }
  }
  function updateChoices() {
    if (!multiple) return;
    const leavingEmptyReview = showingSelected && choices.size === 0;
    const lastReviewedID = leavingEmptyReview ? reviewList.querySelector('[data-media-select]')?.dataset.mediaSelect : null;
    if (leavingEmptyReview) {
      showingSelected = false;
      results.hidden = false;
      review.hidden = true;
      results.scrollTop = browseScroll;
    }
    count.textContent = `${choices.size} ${choices.size === 1 ? 'photo' : 'photos'} selected`;
    confirm.textContent = choices.size ? `Add ${choices.size} ${choices.size === 1 ? 'photo' : 'photos'}` : 'Add photos';
    const message = choices.size >= limit ? 'Album limit reached. Deselect a photo to choose another.' : 'Albums can contain up to 50 photos.';
    if (limitNote.textContent !== message) limitNote.textContent = message;
    confirm.disabled = Boolean(confirming) || choices.size === 0 || results.hasAttribute('aria-busy');
    reviewToggle.textContent = showingSelected ? 'Back to library' : 'Show selected';
    reviewToggle.hidden = !showingSelected && choices.size === 0;
    reviewToggle.disabled = Boolean(confirming);
    reviewToggle.setAttribute('aria-expanded', String(showingSelected));
    clearSelection.hidden = choices.size === 0;
    clearSelection.disabled = Boolean(confirming);
    for (const button of results.querySelectorAll('[data-media-select]')) {
      const id = button.dataset.mediaSelect;
      const selected = choices.has(id);
      const atLimit = choices.size >= limit && !selected && !excludedIDs.has(id);
      button.setAttribute('aria-pressed', String(selected));
      button.classList.toggle('media-card-at-limit', atLimit);
      button.disabled = Boolean(confirming) || excludedIDs.has(id) || atLimit;
      if (!excludedIDs.has(id)) {
        button.setAttribute('aria-label', `${selected ? 'Deselect' : 'Select'} ${button.querySelector('.media-filename').textContent}`);
        button.title = atLimit ? 'Album limit reached. Deselect a photo to choose another.' : '';
        if (atLimit) button.setAttribute('aria-describedby', limitNote.id);
        else button.removeAttribute('aria-describedby');
      }
      if (!excludedIDs.has(id) && !button.querySelector('.media-selection-check')) {
        button.prepend(document.querySelector('#media-selection-check-template').content.cloneNode(true));
      }
      if (excludedIDs.has(id)) {
        button.classList.add('media-card-in-album');
        button.title = 'Added to album';
        button.setAttribute('aria-label', button.querySelector('.media-filename').textContent + ' — added to album, cannot be selected again');
        if (!button.querySelector('.media-album-badge')) {
          button.prepend(document.querySelector('#media-album-badge-template').content.cloneNode(true));
        }
      }
    }
    const hint = results.querySelector('.media-grid')?.previousElementSibling;
    if (hint?.matches('[role="status"]')) {
      const summary = hint.textContent.split(' · ')[0] + ' · Select photos to add.';
      if (hint.textContent !== summary) hint.textContent = summary;
    }
    if (showingSelected) renderSelectionReview();
    else reviewList.replaceChildren();
    if (leavingEmptyReview) {
      const previousPhoto = lastReviewedID ? [...results.querySelectorAll('[data-media-select]:not(:disabled)')].find(button => button.dataset.mediaSelect === lastReviewedID) : null;
      (previousPhoto || results.querySelector('[data-media-select]:not(:disabled), [data-media-filters] input:not([type=hidden])') || dialog.querySelector('[data-close-dialog]')).focus();
    }
  }
  dialog.addEventListener('htmx:config:request', event => {
    if (!dialog.open || confirming) { event.preventDefault(); return; }
    const {ctx} = event.detail;
    if (ctx.sourceElement === confirm) {
      ctx.request.body = new FormData();
      for (const id of choices.keys()) ctx.request.body.append('image', id);
    } else if (!multiple && ctx.sourceElement.matches('[data-media-select]')) {
      focusedChoice = document.activeElement === ctx.sourceElement ? ctx : undefined;
    }
  });
  dialog.addEventListener('htmx:before:request', event => {
    const {ctx} = event.detail;
    if (!dialog.open || confirming) { event.preventDefault(); return; }
    if (ctx.sourceElement === confirm || !multiple && results.contains(ctx.sourceElement) && ctx.sourceElement.matches('[data-media-select]')) {
      if (multiple && choices.size === 0 || results.hasAttribute('aria-busy')) { event.preventDefault(); return; }
      requests.add(ctx);
      confirming = ctx;
      updateChoices();
      setMediaStatus(status, multiple ? 'Checking selected photos…' : 'Checking image…');
      return;
    }
    requests.add(ctx);
    browsing = ctx;
    filtering = browsing.sourceElement.matches('[data-media-filters]');
    results.setAttribute('aria-busy', 'true');
    if (multiple) confirm.disabled = true;
    setMediaStatus(browseStatus, 'Loading images…');
  });
  // HTMX dispatches on document if a response arrives after its source was removed.
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (!requests.has(ctx)) return;
    if ((ctx !== confirming && ctx !== browsing) || !dialog.open || !opener?.isConnected || ctx.request.signal.aborted ||
        ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget || ctx.hx.reswap || ctx.hx.reselect) {
      event.preventDefault();
      return;
    }
    if (ctx === confirming) {
      const marker = multiple ? 'data-album-selection-result' : 'data-image-selection-result';
      const start = '<span ' + marker;
      const text = ctx.text.trimStart();
      if (!ctx.response.headers.get('Content-Type')?.startsWith('text/html') ||
          !(text.startsWith(start + ' ') || text.startsWith(start + '>')) ||
          (multiple && ctx.response.status !== 200)) event.preventDefault();
    } else if (ctx.response.status >= 400) {
      event.preventDefault();
    }
  }, {capture: true, signal: selection.signal});
  document.addEventListener('htmx:error', event => {
    if (requests.has(event.detail.ctx)) event.stopImmediatePropagation();
  }, {capture: true, signal: selection.signal});
  // A search replaces its source form, so completion may dispatch on document.
  document.addEventListener('htmx:finally:request', event => {
    const {ctx} = event.detail;
    if (!requests.delete(ctx)) return;
    if (!dialog.open && requests.size === 0) selection.abort();
    if (ctx === confirming) {
      confirming = undefined;
      if (dialog.open) finishSelection(ctx);
      return;
    }
    if (ctx !== browsing) return;
    browsing = undefined;
    if (!dialog.open) return;
    results.removeAttribute('aria-busy');
    const failed = ctx.status !== 'swapped' || !ctx.response?.raw.ok;
    const restoreFocus = !failed && document.activeElement === browseStatus;
    setMediaStatus(browseStatus, failed ? 'Unable to load images. Try again.' : '', failed);
    if (failed) {
      const retry = document.querySelector('#media-retry-template').content.firstElementChild.cloneNode(true);
      retry.setAttribute('hx-get', ctx.request.action);
      retry.addEventListener('click', () => { browseStatus.tabIndex = -1; browseStatus.focus({preventScroll: true}); });
      browseStatus.append(' ', retry);
      htmx.process(retry);
    }
    if (multiple) confirm.disabled = Boolean(confirming) || choices.size === 0;
    if (restoreFocus) (showingSelected ? reviewToggle : results.querySelector('[data-media-filters] input:not([type=hidden]), [data-media-select]:not(:disabled)') || dialog.querySelector('[data-close-dialog]')).focus({preventScroll: true});
  }, {signal: selection.signal});

  function finishSelection(ctx) {
    if (!opener?.isConnected) return;
    const selector = multiple ? '[data-album-selection-result]' : '[data-image-selection-result]';
    const checked = ctx.status === 'swapped' ? status.querySelector(selector) : null;
    if (!multiple) {
      const restoreFocus = focusedChoice === ctx;
      focusedChoice = undefined;
      const id = checked?.dataset.imageId;
      if (id && ctx.response.status === 200 && id === ctx.request.body.get('image')) {
        select('/images/' + id);
        dialog.close();
      } else {
        if (!checked?.matches('[role="alert"]')) setMediaStatus(status, 'Unable to check this image. Try again.', true);
        // HTMX re-enables the card after the completion event. Do not steal focus
        // if the author has already moved to another control.
        if (restoreFocus) queueMicrotask(() => {
          if (dialog.open && document.activeElement === document.body) ctx.sourceElement.focus({preventScroll: true});
        });
      }
      return;
    }
    if (!checked) {
      setMediaStatus(status, ctx.response?.status === 403 ?
        'Your access may have expired. Keep this page open, sign in again, then retry adding the selected photos.' :
        'Unable to check the selected photos. Try again.', true);
    } else {
      for (const input of checked.querySelectorAll('[data-album-selection-missing]')) choices.delete(input.value);
      if (checked.hasAttribute('data-album-selection-ready')) {
        select([...checked.querySelectorAll('[data-album-selection-image]')].map(input => '/images/' + input.value));
        dialog.close();
        return;
      }
    }
    updateChoices();
  }

  dialog.addEventListener('htmx:after:swap', event => {
    if (event.detail.ctx !== browsing) return;
    if (!multiple) setMediaStatus(status, '');
    updateChoices();
    results.scrollTop = 0;
    if (filtering) {
      results.querySelector('[data-media-filters] button')?.focus({preventScroll: true});
    }
  });
  dialog.addEventListener('click', event => {
    const button = event.target.closest('[data-media-select]');
    if (!multiple || !button || confirming || (results.contains(button) && results.hasAttribute('aria-busy'))) return;
    const id = button.dataset.mediaSelect;
    if (!/^[a-f0-9]{64}\.(png|jpeg|gif)$/.test(id)) return;
    if (excludedIDs.has(id)) return;
    if (choices.has(id)) choices.delete(id);
    else {
      if (choices.size >= limit) return;
      choices.set(id, button.querySelector('.media-filename').textContent);
    }
    updateChoices();
    setMediaStatus(status, '');
  });
  document.addEventListener('htmx:before:cleanup', event => {
    if (event.target.contains?.(opener)) dialog.close();
  }, {signal: selection.signal});
  document.addEventListener('htmx:after:swap', () => {
    if (!opener?.isConnected) dialog.close();
  }, {signal: selection.signal});
  dialog.addEventListener('close', () => {
    if (requests.size === 0) selection.abort();
    for (const {request} of requests) request.abort();
    dialog.remove();
    if (opener?.isConnected) opener.focus({preventScroll: true});
  }, {once: true});
  document.body.append(dialog);
  dialog.showModal();
  updateChoices();
  htmx.process(dialog);
}

const uploads = new WeakMap();

export const uploadStorageFull = form => form.hasAttribute('data-upload-storage-full');

export function updateUploadStorage(form, response) {
  if (response.headers.get('Upload-Storage-Full') !== 'true' || uploadStorageFull(form)) return;
  form.setAttribute('data-upload-storage-full', '');
  disableStorageUploads(form);
}

function disableStorageUploads(root) {
  root.querySelectorAll('[data-upload-storage-full] :is(input[type="file"], .tool-image, [data-image-upload], [data-album-upload], [data-audio-upload], [data-download-upload])').forEach(control => { control.disabled = true; });
  root.querySelectorAll('[data-upload-storage-full] [data-image-status] [data-upload-retry]').forEach(button => { button.remove(); });
}

// Keep Save blocked until every queued upload has finished. One request at a
// time also respects the server's image-processing limit for this form.
export function runFormUpload(form, action) {
  let state = uploads.get(form);
  if (!state) {
    const controls = [...form.querySelectorAll('button, input[type="file"], [data-image-value]')].filter(control => !control.disabled);
    state = {controls, pending: 0, tail: Promise.resolve()};
    uploads.set(form, state);
    form.dataset.uploading = 'true';
    controls.forEach(control => { control.disabled = true; });
  }
  state.pending++;
  const task = state.tail.then(() => form.isConnected ? action() : undefined);
  state.tail = task.catch(() => {});
  return task.finally(() => {
    if (--state.pending) return;
    uploads.delete(form);
    delete form.dataset.uploading;
    state.controls.forEach(control => { control.disabled = false; });
    disableStorageUploads(form);
    form.dispatchEvent(new Event('blog:uploads-finished'));
  });
}

const imageID = /^[a-f0-9]{64}\.(png|jpeg|gif)$/;

// Markdown and batch clients use JSON, as do pickers when HTMX did not load.
export async function uploadImage(file, form) {
  if (file.size > 8 * 1024 * 1024) throw Object.assign(new Error('Choose an image of at most 8 MiB.'), {status: 413});
  const data = new FormData();
  data.append('image', file);
  const response = await fetch('/post/images/upload', {method: 'POST', body: data, redirect: 'error'});
  updateUploadStorage(form, response);
  if (response.status === 401) {
    throw Object.assign(new Error("You're signed out. Sign in again to upload this image."), {code: 'authentication_required'});
  }
  if (!(response.headers.get('Content-Type') || '').includes('application/json')) throw new Error('Unable to upload the image.');
  const result = await response.json();
  if (!response.ok) throw Object.assign(new Error(result?.error || 'Unable to upload the image.'), {status: response.status, code: response.status === 403 ? result?.code : undefined});
  const path = result?.data?.filePath;
  if (typeof path !== 'string' || !path.startsWith('/images/') || !imageID.test(path.slice('/images/'.length))) throw new Error('Invalid image upload response.');
  return path;
}

export function setMediaStatus(status, message, failed = false) {
  status.classList.toggle('upload-error', failed);
  status.setAttribute('role', failed ? 'alert' : 'status');
  status.textContent = message;
}

// Authentication happens in another tab so neither unsaved fields nor the
// selected File leave this page. Retrying is always an explicit user action.
export function showUploadFailure(status, error, retry, preserved = 'Your edits are unchanged.', retryLabel = 'Retry upload') {
  setMediaStatus(status, error.message + ' ' + preserved, true);
  const verify = error.code === 'verification_required';
  if (error.code !== 'authentication_required' && !verify) return;
  status.append(' Keep this page open. After ' + (verify ? 'verifying your email' : 'signing in') + ', return here and retry.');
  const actions = document.querySelector('#upload-recovery-template').content.firstElementChild.cloneNode(true);
  const link = actions.querySelector('a');
  link.href = verify ? '/auth/request/verify' : '/login';
  link.textContent = verify ? 'Verify email in a new tab' : 'Sign in in a new tab';
  if (retry) {
    const button = document.querySelector('#upload-retry-template').content.firstElementChild.cloneNode(true);
    button.textContent = retryLabel;
    button.addEventListener('click', retry);
    actions.append(button);
  }
  status.append(actions);
}

// Post and page previews store an image ID. Profile fields store the complete URL.
function updateImagePreview(picker) {
  const preview = picker.querySelector('[data-image-preview]');
  if (!preview) return; // Link Preview updates its own card from the selected value.
  picker.querySelector('[data-image-missing]')?.remove();
  const empty = picker.querySelector('.image-empty');
  if (empty) empty.hidden = false;
  const value = picker.querySelector('[data-image-value]').value.trim();
  const url = value ? (picker.dataset.imagePrefix || '') + value : picker.dataset.imageDefault;
  preview.hidden = !url;
  if (url) preview.src = url;
  else preview.removeAttribute('src');
}

document.addEventListener('click', event => {
  const upload = event.target.closest('[data-image-upload]');
  if (upload && !upload.form.dataset.uploading) {
    upload.closest('[data-image-picker]').querySelector('input[type="file"]').click();
  }
  const browse = event.target.closest('[data-media-browse]');
  if (browse && !browse.form.dataset.uploading) {
    const picker = browse.closest('[data-image-picker]');
    openMediaLibrary(path => {
      if (!picker.isConnected || browse.form.dataset.uploading) return;
      const input = picker.querySelector('[data-image-value]');
      input.value = path.slice((picker.dataset.imagePrefix || '').length);
      input.dispatchEvent(new Event('input', {bubbles: true}));
      input.dispatchEvent(new Event('change', {bubbles: true}));
      picker.querySelector('input[type="file"]').value = '';
      setMediaStatus(picker.querySelector('[data-image-status]'), 'Image selected. Save to apply.');
    });
  }
  const remove = event.target.closest('[data-image-reset]');
  if (remove) {
    if (remove.form.dataset.uploading) return;
    const picker = remove.closest('[data-image-picker]');
    const input = picker.querySelector('[data-image-value]');
    if (!input.value.trim()) return;
    input.value = '';
    input.dispatchEvent(new Event('input', {bubbles: true}));
    picker.querySelector('input[type="file"]').value = '';
    updateImagePreview(picker);
    setMediaStatus(picker.querySelector('[data-image-status]'), 'Selection cleared. Save to apply.');
  }

});

// Pickers share the editor's validated upload endpoint. Serialize uploads within
// each form so Save cannot race another image selection or submit incomplete URLs.
document.addEventListener('change', event => {
  const input = event.target;
  if (input.matches('[data-image-value]')) {
    updateImagePreview(input.closest('[data-image-picker]'));
    setMediaStatus(input.closest('[data-image-picker]').querySelector('[data-image-status]'), '');
    return;
  }
  if (!input.matches('[data-image-picker] input[type="file"]') || !input.files.length) return;
  uploadPickerImage(input.closest('[data-image-picker]'), input.files[0]);
  input.value = '';
});

async function uploadPickerFragment(status, file, form) {
  const listeners = new AbortController();
  const options = {signal: listeners.signal};
  let request;
  status.addEventListener('htmx:config:request', ({detail: {ctx}}) => {
    request = ctx;
    // Do not send the surrounding editor form.
    ctx.request.body = new FormData();
    ctx.request.body.append('image', file);
  }, {...options, once: true});
  status.addEventListener('htmx:before:cleanup', () => request?.request.abort(), options);
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (ctx !== request) return;
    if (form.isConnected) updateUploadStorage(form, ctx.response);
    if (!status.isConnected || ctx.request.signal.aborted ||
        !ctx.response.headers.get('Content-Type')?.startsWith('text/html') ||
        !/^<span data-image-upload-result[ >]/.test(ctx.text.trimStart()) || Object.keys(ctx.hx).length) {
      delete ctx.hx.trigger; // HTMX dispatches response triggers even when a swap is canceled.
      event.preventDefault();
      return;
    }
    setMediaStatus(status, '', ctx.response.status >= 400);
  }, {...options, capture: true});
  document.addEventListener('htmx:error', event => {
    if (event.detail.ctx && event.detail.ctx === request) event.stopImmediatePropagation();
  }, {...options, capture: true});
  try {
    await htmx.ajax('POST', status.getAttribute('hx-post'), {source: status});
    if (!status.isConnected) return;
    const result = request?.status === 'swapped' ? status.firstElementChild : null;
    const id = result?.dataset.imageId;
    if (result?.matches('[data-image-upload-result]')) {
      if (request.response.status === 200 && imageID.test(id)) return '/images/' + id;
      if (request.response.status >= 400) return;
    }
    throw new Error('Unable to confirm the image upload.');
  } finally {
    listeners.abort();
  }
}

async function uploadPickerImage(picker, file) {
  const input = picker.querySelector('input[type="file"]');
  const form = input.form;
  if (!picker.isConnected || input.matches(':disabled') || form.dataset.uploading || uploadStorageFull(form)) return;
  const status = picker.querySelector('[data-image-status]');
  const htmxUpload = Boolean(window.htmx);
  const button = picker.querySelector('[data-image-upload]');
  const focused = status.contains(document.activeElement) || document.activeElement === button;
  if (file.size > 8 * 1024 * 1024) {
    setMediaStatus(status, 'Choose an image of at most 8 MiB. The current image is unchanged.', true);
    return;
  }
  const retry = () => uploadPickerImage(picker, file);
  setMediaStatus(status, 'Uploading image…');
  await runFormUpload(form, async () => {
    try {
      const path = htmxUpload ? await uploadPickerFragment(status, file, form) : await uploadImage(file, form);
      if (!picker.isConnected) return;
      if (!path) {
        const retryButton = status.querySelector('[data-upload-retry]');
        if (uploadStorageFull(form)) retryButton?.remove();
        else retryButton?.addEventListener('click', retry, {once: true});
        return;
      }
      picker.querySelector('[data-image-value]').value = path.slice((picker.dataset.imagePrefix || '').length);
      picker.querySelector('[data-image-value]').dispatchEvent(new Event('input', {bubbles: true}));
      updateImagePreview(picker);
      if (!htmxUpload) setMediaStatus(status, 'Image uploaded. Save to apply.');
    } catch (error) {
      if (!picker.isConnected) return;
      showUploadFailure(status, error, retry);
      if (uploadStorageFull(form)) status.querySelector('[data-upload-retry]')?.remove();
      else if (htmxUpload && !status.querySelector('[data-upload-retry]')) {
        const retryButton = document.querySelector('#upload-retry-template').content.firstElementChild.cloneNode(true);
        retryButton.addEventListener('click', retry, {once: true});
        status.append(' ', retryButton);
      }
    }
  });
  if (focused && picker.isConnected && document.activeElement === document.body) {
    (status.querySelector('a, [data-upload-retry]') || (button.disabled ? null : button))?.focus({preventScroll: true});
  }
}

document.addEventListener('close', event => {
  if (!event.target.matches('dialog.component-dialog:not([open])')) return;
  for (const status of event.target.querySelectorAll('[data-image-status]')) setMediaStatus(status, '');
}, true);

document.addEventListener('submit', event => {
  if (event.target.dataset.uploading) {
    event.preventDefault();
    event.stopImmediatePropagation();
    return;
  }
}, true);

function initialize(root) {
  root.querySelectorAll('.image-upload-controls').forEach(controls => { controls.hidden = false; });
  disableStorageUploads(root);
}
document.addEventListener('htmx:after:process', event => initialize(event.target.parentElement || event.target));
document.addEventListener('blog:component-panel', event => initialize(event.target));
initialize(document);
