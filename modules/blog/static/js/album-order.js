import {enableAlbumReordering} from './album-reorder.js';
import {allowEditorFragment, watchEditorRequest} from './editor-fragment.js';

// Reordering stays provisional until Done. The post editor owns persistence.
export function openAlbumOrder(photos, source, apply, opener = document.activeElement) {
  if (!window.htmx || document.querySelector('.album-order-dialog')) return;
  const dialog = document.querySelector('#album-order-template').content.firstElementChild.cloneNode(true);
  dialog.style.setProperty('--album-order-width', Math.min(960, photos.length * 320 + 24) + 'px');
  dialog.querySelector('[name=albumOrder]').value = source;
  const load = dialog.querySelector('[data-album-order-load]');
  const feedback = dialog.querySelector('[role=status]');
  const events = new AbortController();
  let request;
  let retryFocused;
  let cleanup = () => {};
  dialog.addEventListener('htmx:before:request', event => {
    request = event.detail.ctx;
    watchEditorRequest(request);
    retryFocused = document.activeElement === load;
    load.hidden = true;
    feedback.textContent = 'Loading photos…';
    feedback.classList.remove('upload-error');
    feedback.setAttribute('role', 'status');
    dialog.setAttribute('aria-busy', 'true');
  });
  document.addEventListener('htmx:after:request', event => {
    if (event.detail.ctx !== request) return;
    const accepted = allowEditorFragment(event, dialog.open && opener?.isConnected, (html, code) =>
      code === 200 ? html.startsWith('<h2 id="album-order-title" data-album-order-result>') :
        code >= 400 && html.startsWith('<span data-album-order-error>'));
    if (accepted && request.response.status >= 400) {
      request.target = feedback;
      feedback.classList.add('upload-error');
      feedback.setAttribute('role', 'alert');
    }
  }, {capture: true, signal: events.signal});
  document.addEventListener('htmx:error', event => {
    if (event.detail.ctx === request) event.stopImmediatePropagation();
  }, {capture: true, signal: events.signal});
  dialog.addEventListener('htmx:after:swap', event => {
    if (event.detail.ctx !== request || !dialog.open || request.target !== dialog) return;
    cleanup = enableAlbumOrder(dialog, photos, apply, events.signal);
    dialog.querySelector('[data-album-drag]').focus({preventScroll: true});
  });
  document.addEventListener('htmx:finally:request', event => {
    const {ctx} = event.detail;
    if (ctx !== request) return;
    request = undefined;
    if (!dialog.open) { events.abort(); return; }
    dialog.removeAttribute('aria-busy');
    if (ctx.status !== 'swapped' || ctx.target === feedback) {
      if (ctx.status !== 'swapped') {
        const code = ctx.response?.status;
        feedback.textContent = code === 401 || code === 403 ? 'Your access may have expired. Keep this page open, sign in again, then retry.' : 'Unable to load the photo order. Your edits are unchanged. Try again.';
      }
      feedback.classList.add('upload-error');
      feedback.setAttribute('role', 'alert');
      load.hidden = false;
      if (retryFocused && document.activeElement === document.body) load.focus({preventScroll: true});
    }
  }, {signal: events.signal});
  document.addEventListener('htmx:before:swap', event => {
    const candidate = event.detail.ctx.target;
    const target = typeof candidate === 'string' ? document.querySelector(candidate) : candidate;
    if (target?.contains(opener)) dialog.close();
  }, {signal: events.signal});
  document.addEventListener('htmx:after:swap', () => {
    if (!opener?.isConnected) dialog.close();
  }, {signal: events.signal});
  dialog.addEventListener('close', () => {
    if (!request) events.abort();
    request?.request.abort();
    cleanup();
    dialog.remove();
    if (opener?.isConnected) opener.focus({preventScroll: true});
  }, {once: true});
  document.body.append(dialog);
  dialog.showModal();
  htmx.process(dialog);
}

function enableAlbumOrder(dialog, photos, apply, signal) {
  const ordered = [...photos];
  const grid = matchMedia('(min-width: 360px)');
  const list = dialog.querySelector('.album-order-list');
  const status = dialog.querySelector('.album-order-status');
  let highlighted;
  let highlightTimer;
  dialog.addEventListener('keydown', event => {
    const caption = event.target.closest('.album-order-caption[open]');
    if (event.key !== 'Escape' || !caption) return;
    event.preventDefault();
    event.stopPropagation();
    caption.open = false;
    caption.querySelector('summary').focus({preventScroll: true});
  });
  const done = dialog.querySelector('[data-album-order-done]');
  done.addEventListener('click', () => {
    ordering.cancel();
    if (ordered.some((photo, index) => photo !== photos[index])) apply(ordered);
    dialog.close();
  });
  function announce(message) { status.textContent = message; }
  function positions() {
    [...list.children].forEach((row, index) => {
      row.dataset.albumIndex = index;
      row.querySelector('[data-album-drag]').setAttribute('aria-label', `Reorder photo ${index + 1}`);
      for (const direction of ['up', 'down']) {
        const button = row.querySelector(`[data-album-move=${direction}]`);
        const movement = grid.matches ? direction === 'up' ? 'back' : 'forward' : direction;
        button.disabled = direction === 'up' ? index === 0 : index === ordered.length - 1;
        button.setAttribute('aria-label', `Move photo ${index + 1} ${movement}`);
        button.title = `Move ${movement}`;
      }
    });
  }
  function move(from, to) {
    if (from === to || from < 0 || to < 0 || from >= ordered.length || to >= ordered.length) return false;
    const row = list.children[from];
    const focus = row.contains(document.activeElement) ? document.activeElement : null;
    const target = to > from ? list.children[to].nextSibling : list.children[to];
    ordered.splice(to, 0, ordered.splice(from, 1)[0]);
    list.insertBefore(row, target);
    positions();
    (focus?.disabled ? row.querySelector('[data-album-move]:not(:disabled)') : focus)?.focus({preventScroll: true});
    highlightPhoto(row);
    return true;
  }
  function highlightPhoto(row) {
    clearTimeout(highlightTimer);
    highlighted?.classList.remove('album-photo-moved');
    highlighted = row;
    row.classList.add('album-photo-moved');
    highlightTimer = setTimeout(() => {
      row.classList.remove('album-photo-moved');
      highlighted = null;
    }, 900);
  }
  const ordering = enableAlbumReordering(list, {move, announce, dropped: highlightPhoto, disabled: () => !dialog.open, scrollRoot: list});
  function moved(row) {
    row.scrollIntoView({block: 'nearest'});
    announce(`Photo moved to position ${Number(row.dataset.albumIndex) + 1} of ${ordered.length}.`);
  }
  list.addEventListener('click', event => {
    const button = event.target.closest('[data-album-move]');
    if (!button || button.disabled || ordering.dragging) return;
    const row = button.closest('[data-album-index]');
    const from = Number(row.dataset.albumIndex);
    if (move(from, from + (button.dataset.albumMove === 'up' ? -1 : 1))) moved(row);
  });
  grid.addEventListener('change', positions, {signal});
  positions();
  return () => {
    ordering.cancel();
    clearTimeout(highlightTimer);
  };
}
