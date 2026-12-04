import {enableAlbumReordering} from './album-reorder.js';

// Reordering stays provisional until Done. The post editor owns persistence.
export function openAlbumOrder(photos, apply, opener = document.activeElement) {
  if (document.querySelector('.album-order-dialog')) return;
  const ordered = [...photos];
  const grid = matchMedia('(min-width: 360px)');
  const dialog = document.querySelector('#album-order-template').content.firstElementChild.cloneNode(true);
  dialog.style.setProperty('--album-order-width', Math.min(960, photos.length * 320 + 24) + 'px');
  const help = dialog.querySelector('#album-order-instructions');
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
  ordered.forEach((photo, index) => {
    const row = document.querySelector('#album-order-photo-template').content.firstElementChild.cloneNode(true);
    const handle = row.querySelector('[data-album-drag]');
    const image = handle.querySelector('img');
    image.src = photo.path + '?variant=thumbnail';
    image.srcset = `${photo.path}?variant=thumbnail 1x, ${photo.path} 2x`;
    const caption = row.querySelector('.album-order-caption');
    caption.hidden = !photo.caption;
    const text = caption.querySelector('p');
    text.id = `album-order-caption-${index}`;
    text.textContent = photo.caption;
    caption.querySelector('summary span').textContent = photo.caption;
    if (photo.caption) {
      handle.setAttribute('aria-describedby', `${help.id} ${text.id}`);
      for (const button of row.querySelectorAll('[data-album-move]')) button.setAttribute('aria-describedby', text.id);
    }
    list.append(row);
  });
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
  const events = new AbortController();
  grid.addEventListener('change', positions, {signal: events.signal});
  document.addEventListener('htmx:before:swap', event => {
    const candidate = event.detail.ctx.target;
    const target = typeof candidate === 'string' ? document.querySelector(candidate) : candidate;
    if (target?.contains(opener)) dialog.close();
  }, {signal: events.signal});
  dialog.addEventListener('close', () => {
    ordering.cancel();
    clearTimeout(highlightTimer);
    events.abort();
    dialog.remove();
    if (opener?.isConnected) opener.focus({preventScroll: true});
  }, {once: true});
  document.body.append(dialog);
  positions();
  dialog.showModal();
}
