import {enableAlbumGestures} from './album-gestures.js';
import {allowEditorFragment, watchEditorRequest} from './editor-fragment.js';

function viewerStatus(dialog, message, retry = false) {
  const status = dialog.querySelector('.album-viewer-status');
  status.hidden = !message;
  status.querySelector('[data-album-feedback]').textContent = message;
  status.querySelector('[data-album-retry]').hidden = !retry;
}

function enableMarkdownImageLinks(root) {
  const template = document.querySelector('#markdown-image-link-template');
  if (!template || typeof HTMLDialogElement === 'undefined') return;
  for (const image of root.querySelectorAll('.post-body img[data-markdown-image]')) {
    const src = image.getAttribute('src');
    if (!src?.trim() || !/^https?:\/\//.test(image.src) || image.closest('a')) continue;
    const link = template.content.firstElementChild.cloneNode(true);
    const description = image.alt.trim();
    link.href = src;
    link.setAttribute('aria-label', description ? `Enlarge image: ${description}` : 'Enlarge image');
    image.replaceWith(link);
    link.prepend(image);
  }
}

document.addEventListener('htmx:after:process', event => enableMarkdownImageLinks(event.target.parentElement || event.target));
enableMarkdownImageLinks(document);

function fadeImageTools(dialog, tools, openEvent, signal) {
  let mouse = openEvent.pointerType === 'mouse' || (!openEvent.pointerType && openEvent.detail > 0 && matchMedia('(pointer: fine)').matches);
  let timer;
  function reveal(withMouse = mouse) {
    mouse = withMouse;
    clearTimeout(timer);
    tools.removeAttribute('data-idle');
    if (mouse) timer = setTimeout(() => {
      if (!dialog.querySelector('[data-album-image]').hidden) tools.setAttribute('data-idle', '');
    }, 3000);
  }
  const pointer = event => reveal(event.pointerType === 'mouse');
  dialog.addEventListener('pointermove', pointer, {signal});
  dialog.addEventListener('pointerdown', pointer, {signal});
  dialog.addEventListener('keydown', () => reveal(false), {signal});
  dialog.addEventListener('wheel', () => reveal(), {passive: true, signal});
  signal.addEventListener('abort', () => clearTimeout(timer), {once: true});
  return reveal;
}

// Real image links remain usable without JavaScript. The native dialog traps
// focus. The viewer owns presentation only, not album content or persistence.
(() => {
  let active;
  let activeSource;
  let dispose = () => {};
  function openViewer(event, reader) {
    const opener = event.target.closest('[data-album-photo], [data-view-image]');
    if (!opener || (!reader && !opener.hasAttribute('data-view-image')) || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const standalone = opener.hasAttribute('data-view-image');
    const source = standalone ? opener : opener.closest('.photo-album, [data-album-editor]');
    const template = document.querySelector('#album-viewer-template');
    if (!source || !template || typeof HTMLDialogElement === 'undefined') return;
    if (!reader) event.preventDefault();
    if (!reader) active?.close();
    const scroll = reader ? readerScroll : {x: scrollX, y: scrollY};
    const renderedRequest = readerRequest;
    const ownsStatus = () => !reader || readerRequest === renderedRequest;
    const total = reader ? Number(reader.querySelector('[data-album-count]').dataset.albumCount) : 1;
    const index = reader ? Number(reader.querySelector('[data-album-selected]').dataset.albumSelected) - 1 : 0;
    let request = 0;
    let pending;
    let loading = true;
    let loadingTimer;
    const dialog = reader || template.content.firstElementChild.cloneNode(true);
    const events = new AbortController();
    const header = dialog.querySelector('header');
    const zoom = dialog.querySelector('[data-album-zoom]');
    const captionToggle = dialog.querySelector('[data-album-captions]');
    const thumbnailsToggle = dialog.querySelector('[data-album-thumbnails]');
    let captionsVisible = captionToggle.getAttribute('aria-pressed') !== 'false';
    let thumbnailsVisible = thumbnailsToggle.hasAttribute('aria-pressed') ? thumbnailsToggle.getAttribute('aria-pressed') === 'true' : !matchMedia('(max-width: 600px)').matches;
    captionToggle.hidden = false;
    captionToggle.disabled = false;
    thumbnailsToggle.disabled = false;
    thumbnailsToggle.hidden = total < 2;
    const close = dialog.querySelector('[data-album-close]');
    function label(button, text) { button.setAttribute('aria-label', text); button.title = text; }
    const singleImage = total === 1;
    dialog.classList.toggle('album-viewer-single', singleImage);
    label(close, singleImage ? 'Collapse image' : 'Close album');
    dialog.querySelector('.album-viewer-tools').removeAttribute('data-idle');
    let revealTools;
    if (singleImage) {
      const tools = header.querySelector('.album-viewer-tools');
      revealTools = fadeImageTools(dialog, tools, event, events.signal);
      captionToggle.hidden = reader ? !dialog.querySelector('.album-viewer-caption-text').textContent : !opener.dataset.caption;
    }
    if (standalone) {
      dialog.setAttribute('aria-label', 'Image viewer');
    }
    const figure = dialog.querySelector('figure');
    if (!reader) figure.classList.toggle('album-viewer-with-captions', Boolean(opener.dataset.caption));
    const frame = dialog.querySelector('.album-viewer-image-frame');
    frame.toggleAttribute('data-dismiss-on-tap', singleImage);
    const image = dialog.querySelector('[data-album-image]');
    const caption = dialog.querySelector('figcaption');
    const captionText = caption.querySelector('.album-viewer-caption-text');
    const captionDetails = caption.querySelector('details');
    captionDetails.addEventListener('toggle', positionCaption, {signal: events.signal});
    const retry = dialog.querySelector('[data-album-retry]');
    retry.addEventListener('click', () => {
      frame.focus({preventScroll: true});
      if (reader) {
        beginImageLoad();
        image.hidden = false;
        image.src = image.src;
      } else show(index);
    }, {signal: events.signal});
    function positionCaption() {
      if (!image.naturalWidth || !image.naturalHeight) return;
      const box = image.getBoundingClientRect();
      if (!box.width || !box.height) return;
      const viewport = frame.getBoundingClientRect();
      const container = figure.getBoundingClientRect();
      const ratio = image.naturalWidth / image.naturalHeight;
      const width = Math.min(box.width, box.height * ratio);
      const height = width / ratio;
      const left = Math.max(viewport.left, box.left + (box.width - width) / 2);
      const right = Math.min(viewport.right, box.left + (box.width + width) / 2);
      const bottom = Math.min(viewport.bottom, box.top + (box.height + height) / 2);
      caption.style.left = left - container.left + 'px';
      caption.style.top = bottom - container.top + 8 + 'px';
      caption.style.width = Math.max(0, right - left) + 'px';
      if (captionDetails.open) {
        const top = Math.min(bottom + 8, container.bottom - 8 - caption.getBoundingClientRect().height);
        caption.style.top = Math.max(8, top - container.top) + 'px';
      }
    }
    const captionLayout = new ResizeObserver(positionCaption);
    captionLayout.observe(frame);
    image.addEventListener('load', positionCaption, {signal: events.signal});
    const navigation = dialog.querySelector('.album-viewer-thumbnails');
    const thumbnails = [...navigation.querySelectorAll('[data-album-thumbnail]')];
    function scrollThumbnail() {
      if (dialog.open && !navigation.hidden) thumbnails[index].scrollIntoView({block: 'nearest', inline: 'nearest'});
    }
    function presentation() {
      caption.hidden = image.hidden || !captionsVisible || !captionText.textContent;
      captionToggle.disabled = image.hidden || !captionText.textContent;
      captionToggle.setAttribute('aria-pressed', String(captionsVisible));
      captionToggle.title = !captionText.textContent ? 'No caption for this photo' : captionsVisible ? 'Hide captions' : 'Show captions';
      navigation.hidden = !thumbnailsVisible || total < 2;
      thumbnailsToggle.setAttribute('aria-pressed', String(thumbnailsVisible));
      thumbnailsToggle.title = thumbnailsVisible ? 'Hide thumbnails' : 'Show thumbnails';
      scrollThumbnail();
      positionCaption();
    }
    const gestures = enableAlbumGestures(frame, image, {
      enabled: () => !loading,
      navigate: direction => { if (total > 1) show(index + direction); },
      dismiss: singleImage ? () => dialog.close() : undefined,
      changed: scale => {
        label(zoom, scale > 1 ? 'Reset zoom' : 'Zoom in');
        positionCaption();
      }
    });
    image.addEventListener('load', gestures.refresh, {signal: events.signal});
    zoom.addEventListener('click', () => gestures.zoom(gestures.scale > 1 ? 1 : 2), {signal: events.signal});
    captionToggle.addEventListener('click', () => { captionsVisible = !captionsVisible; if (!captionsVisible) captionDetails.open = false; presentation(); }, {signal: events.signal});
    thumbnailsToggle.addEventListener('click', () => { thumbnailsVisible = !thumbnailsVisible; presentation(); }, {signal: events.signal});
    function clearLoadingMessage() {
      clearTimeout(loadingTimer);
      if (ownsStatus()) viewerStatus(dialog, '');
    }
    function beginImageLoad() {
      clearLoadingMessage();
      loading = true;
      zoom.disabled = true;
      frame.setAttribute('aria-busy', 'true');
      // Keep quick loads quiet, including retries. Slow loads need feedback.
      loadingTimer = setTimeout(() => {
        if (loading && dialog.open && ownsStatus()) viewerStatus(dialog, 'Loading photo…');
      }, 300);
    }
    function failed() {
      clearLoadingMessage();
      gestures.reset();
      loading = false;
      image.hidden = true;
      caption.hidden = true;
      captionToggle.disabled = true;
      scrollThumbnail();
      zoom.disabled = true;
      if (ownsStatus()) frame.removeAttribute('aria-busy');
      if (!ownsStatus()) return;
      viewerStatus(dialog, 'Unable to load this photo.', true);
    }
    image.addEventListener('error', failed, {signal: events.signal});
    function show(next, focusThumbnail = false) {
      if (reader) {
        const position = (next + thumbnails.length) % thumbnails.length;
        if (focusThumbnail) thumbnails[position]?.focus({preventScroll: true});
        thumbnails[position]?.click();
        return;
      }
      if (image.hidden) {
        caption.hidden = true;
        captionToggle.disabled = true;
      }
      beginImageLoad();
      const currentRequest = ++request;
      if (pending) pending.onload = pending.onerror = null;
      pending = new Image();
      pending.onload = () => {
        if (currentRequest !== request || !dialog.open) return;
        gestures.reset();
        image.alt = opener.querySelector('img').alt || 'Image';
        image.src = opener.href;
        image.hidden = false;
        captionDetails.open = false;
        captionText.textContent = opener.dataset.caption || '';
        captionDetails.querySelector('summary span').textContent = captionText.textContent;
        captionText.scrollTop = 0;
        presentation();
        loading = false;
        zoom.disabled = false;
        revealTools?.();
        clearLoadingMessage();
        if (ownsStatus()) frame.removeAttribute('aria-busy');
      };
      pending.onerror = () => { if (currentRequest === request && dialog.open) failed(); };
      pending.src = opener.href;
    }
    if (!reader) dialog.querySelectorAll('[data-album-prev], [data-album-next]').forEach(button => { button.hidden = true; });
    dialog.addEventListener('keydown', event => {
      if (event.ctrlKey || event.metaKey || event.altKey || event.target.matches('input, textarea, select')) return;
      if (event.key === 'Escape') {
        event.preventDefault();
        if (captionDetails.open) {
          captionDetails.open = false;
          captionDetails.querySelector('summary').focus({preventScroll: true});
        }
        else if (!singleImage && gestures.scale > 1) gestures.reset();
        else dialog.close();
        return;
      }
      if (caption.contains(event.target)) return;
      if (['+', '=', '-', '0'].includes(event.key) && !loading && !image.hidden) {
        event.preventDefault();
        gestures.zoom(event.key === '0' ? 1 : gestures.scale * (event.key === '-' ? 1 / 1.5 : 1.5));
        return;
      }
      if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
      const arrow = event.key.startsWith('Arrow');
      const vertical = event.key === 'ArrowUp' || event.key === 'ArrowDown';
      const thumbnail = event.target.closest('[data-album-thumbnail]');
      if (gestures.scale > 1 && arrow && !thumbnail) {
        event.preventDefault();
        gestures.pan(event.key === 'ArrowLeft' ? 60 : event.key === 'ArrowRight' ? -60 : 0, event.key === 'ArrowUp' ? 60 : event.key === 'ArrowDown' ? -60 : 0);
      } else if (!singleImage && !vertical) {
        event.preventDefault();
        show(event.key === 'Home' ? 0 : event.key === 'End' ? total - 1 : index + (event.key === 'ArrowRight' ? 1 : -1), Boolean(thumbnail));
      }
    }, {signal: events.signal});
    dialog.addEventListener('cancel', event => { event.preventDefault(); dialog.close(); }, {signal: events.signal});
    const cleanup = () => {
      events.abort();
      ++request;
      clearLoadingMessage();
      if (pending) pending.onload = pending.onerror = null;
      gestures.destroy();
      captionLayout.disconnect();
      if (dispose === cleanup) dispose = () => {};
    };
    dispose = cleanup;
    dialog.addEventListener('close', () => {
      cleanup();
      if (reader?.open) return; // A queued close event must not clear a reopened reader.
      if (!reader) dialog.remove();
      if (active === dialog) {
        active = null;
        activeSource = null;
        if (opener.isConnected) {
          opener.focus({preventScroll: true});
          window.scrollTo(scroll.x, scroll.y);
        }
      }
    }, {once: true, signal: events.signal});
    if (!reader) document.body.append(dialog);
    active = dialog;
    activeSource = source;
    if (!dialog.open) dialog.showModal();
    presentation();
    if (reader) {
      const loaded = () => {
        if (!image.naturalWidth) return;
        loading = false;
        image.hidden = false;
        zoom.disabled = false;
        clearLoadingMessage();
        if (ownsStatus()) frame.removeAttribute('aria-busy');
        presentation();
        gestures.refresh();
        revealTools?.();
      };
      image.addEventListener('load', loaded, {signal: events.signal});
      beginImageLoad();
      if (image.complete) image.naturalWidth ? loaded() : failed();
    } else show(index);
  }
  document.addEventListener('click', event => {
    if (!event.target.closest('[data-album-reader]')) openViewer(event);
  });
  const reader = document.querySelector('#album-reader');
  const readerContent = reader?.querySelector('#album-reader-content');
  let readerEvent, readerRequest, readerFocus, readerTimer, readerScroll;
  const targetsReader = ctx => reader && ctx && (ctx.target === readerContent || ctx.target === '#album-reader-content');
  document.addEventListener('htmx:config:request', event => {
    const ctx = event.detail.ctx;
    if (!targetsReader(ctx) || ctx.request.method !== 'POST') return;
    const editor = ctx.sourceElement.closest('[data-album-editor]');
    const source = editor ? editor.querySelector('textarea[name]').value : ctx.request.body.get('albumPreview');
    // HTMX 4 collects the enclosing form too. Keep only this album's payload.
    ctx.request.body = new FormData();
    ctx.request.body.set('albumPreview', source);
  });
  document.addEventListener('htmx:before:request', event => {
    const ctx = event.detail.ctx;
    if (!targetsReader(ctx)) return;
    readerRequest = ctx;
    watchEditorRequest(ctx);
    clearTimeout(readerTimer);
    readerFocus = readerContent.contains(document.activeElement) ? document.activeElement.id : '';
    if (!reader.open) {
      active?.close();
      dispose();
      readerEvent = {target: ctx.sourceElement, button: 0};
      readerScroll = {x: scrollX, y: scrollY};
      reader.className = 'album-viewer';
      const shell = document.querySelector('#album-viewer-template').content.firstElementChild.cloneNode(true);
      shell.querySelectorAll('button:not([data-album-close])').forEach(button => { button.disabled = true; });
      const header = shell.querySelector('header');
      header.querySelector('p').id = 'album-reader-count';
      reader.querySelector('header')?.remove();
      reader.prepend(header);
      readerContent.replaceChildren(...shell.querySelector('.album-viewer-content').childNodes);
      reader.showModal();
    }
    reader.setAttribute('aria-busy', 'true');
    reader.querySelector('.album-viewer-image-frame').setAttribute('aria-busy', 'true');
    viewerStatus(reader, '');
    readerTimer = setTimeout(() => { if (reader.open && readerRequest === ctx) viewerStatus(reader, 'Loading photo…'); }, 300);
  });
  document.addEventListener('htmx:before:swap', event => {
    const ctx = event.detail.ctx;
    if (!targetsReader(ctx)) return;
    dispose();
  }, {capture: true});
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (!targetsReader(ctx)) return;
    allowEditorFragment(event, reader.open && ctx === readerRequest, (html, code) =>
      code === 200 && html.startsWith('<p id="album-reader-count" hx-swap-oob="innerHTML">'));
  }, {capture: true});
  document.addEventListener('htmx:after:swap', event => {
    if (!targetsReader(event.detail.ctx) || !reader.open) return;
    openViewer(readerEvent, reader);
    // Keep keyboard navigation on the equivalent control after a fragment swap.
    if (readerFocus) reader.querySelector('#' + CSS.escape(readerFocus))?.focus({preventScroll: true});
    if (!reader.contains(document.activeElement) || document.activeElement.disabled) reader.querySelector('.album-viewer-image-frame').focus({preventScroll: true});
  });
  document.addEventListener('htmx:error', event => {
    if (readerRequest && event.detail.ctx === readerRequest) event.stopImmediatePropagation();
  }, {capture: true});
  document.addEventListener('htmx:finally:request', event => {
    const ctx = event.detail.ctx;
    if (ctx !== readerRequest || !reader.open) return;
    clearTimeout(readerTimer);
    reader.removeAttribute('aria-busy');
    if (ctx.status !== 'swapped') {
      reader.querySelector('.album-viewer-image-frame').removeAttribute('aria-busy');
      viewerStatus(reader, ctx.response?.status === 403 ? 'Your access may have expired. Close the viewer and sign in again to preview this album.' : ctx.response?.status === 404 ? 'This album is no longer available. Close the viewer and reload the page.' : 'Unable to load this photo. Close the viewer and try again.');
    }
  });
  reader?.addEventListener('close', () => {
    if (reader.open) return;
    clearTimeout(readerTimer);
    readerRequest?.request.abort();
    readerRequest = null;
    reader.removeAttribute('aria-busy');
    reader.className = '';
    reader.querySelector('header')?.remove();
    readerContent.replaceChildren();
    if (!active || active === reader) {
      readerEvent?.target.focus({preventScroll: true});
      if (readerScroll) window.scrollTo(readerScroll.x, readerScroll.y);
    }
    readerEvent = null;
    readerScroll = null;
  });
  function navigationTarget(event) {
    const candidate = event.detail.ctx.target;
    return typeof candidate === 'string' ? document.querySelector(candidate) : candidate;
  }
  document.addEventListener('htmx:before:cleanup', event => {
    if (active && event.target.contains?.(activeSource)) active.close();
  });
  document.addEventListener('htmx:before:swap', event => {
    if (active && navigationTarget(event)?.contains(activeSource)) active.close();
    if (reader?.open && navigationTarget(event)?.contains(readerEvent?.target)) reader.close();
  });
  document.addEventListener('htmx:after:swap', () => {
    if (active && !activeSource.isConnected) active.close();
  });
})();
