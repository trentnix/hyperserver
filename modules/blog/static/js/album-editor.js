import {openMediaLibrary, uploadImage, runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull} from './media.js';
import {openAlbumOrder} from './album-order.js';
import {initializeComponentPanels, registerComponent} from './post-components.js';

const editors = new WeakMap();
const photoLine = /^!\[((?:\\.|[^\]\\])*)\]\((\/images\/[a-f0-9]{64}\.(?:png|jpeg|gif))\)$/;
const escaped = caption => caption.replace(/[\\\[\]]/g, '\\$&');

function initialize(root) {
  root.querySelectorAll('[data-album-editor]').forEach(section => {
    if (editors.has(section)) return;
    const source = section.querySelector('textarea[name]');
    const form = source.form;
    const uploadButton = section.querySelector('[data-album-upload]');
    const input = section.querySelector('[data-album-files]');
    const browseButton = section.querySelector('[data-album-browse]');
    const list = section.querySelector('[data-album-list]');
    const status = section.querySelector('[data-album-status]');
    const progress = section.querySelector('[data-album-upload-progress]');
    const recovery = section.querySelector('[data-album-recovery]');
    let photos = [];
    let removed = [];
    const cards = new Map();

    function updatePositions() {
      [...list.children].forEach((item, index) => {
        item.dataset.albumIndex = index;
        item.querySelector('[data-album-remove]').setAttribute('aria-label', 'Remove photo ' + (index + 1) + ' from album');
        item.querySelector('[data-album-caption]').setAttribute('aria-label', 'Caption for photo ' + (index + 1));
        const preview = item.querySelector('[data-album-photo]');
        preview.setAttribute('aria-label', 'Preview photo ' + (index + 1));
        preview.dataset.caption = photos[index].caption;
        preview.querySelector('img').alt = photos[index].caption || 'Photo ' + (index + 1);
      });
    }

    function serialize() {
      source.value = photos.map(photo => `![${escaped(photo.caption)}](${photo.path})`).join('\n');
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function updateRecovery() {
      removed = removed.filter(entry => !photos.some(photo => photo.path === entry.photo.path));
      recovery.hidden = removed.length === 0;
      const message = `${removed.length} ${removed.length === 1 ? 'photo removed.' : 'photos removed.'}${photos.length >= 50 ? ' Remove a photo to make room for Undo.' : ''}`;
      const text = recovery.querySelector('[data-album-recovery-message]');
      if (text.textContent !== message) text.textContent = message;
      recovery.querySelector('[data-album-undo]').disabled = Boolean(form.dataset.uploading) || photos.length >= 50;
    }

    function render() {
      section.querySelector('[data-component-remove]').disabled = Boolean(form.dataset.uploading);
      const remaining = 50 - photos.length;
      const cannotAdd = Boolean(form.dataset.uploading) || remaining === 0;
      uploadButton.disabled = input.disabled = cannotAdd || uploadStorageFull(form);
      if (browseButton) browseButton.disabled = cannotAdd;
      const capacity = section.querySelector('[data-album-capacity]');
      capacity.hidden = remaining > 10;
      capacity.textContent = remaining === 0 ? 'Album full (50 photos)' : `${remaining} ${remaining === 1 ? 'space' : 'spaces'} left`;
      section.querySelector('[data-album-count]').textContent = photos.length ? `${photos.length} ${photos.length === 1 ? 'photo' : 'photos'}` : '';
      section.querySelector('[data-album-reorder]').disabled = Boolean(form.dataset.uploading) || photos.length < 2;
      section.querySelector('[data-album-reorder]').hidden = photos.length < 2;
      for (const [path, item] of cards) {
        if (photos.some(photo => photo.path === path)) continue;
        item.remove();
        cards.delete(path);
      }
      photos.forEach((photo, index) => {
        const existing = cards.get(photo.path);
        if (existing) {
          const caption = existing.querySelector('[data-album-caption]');
          if (caption.value !== photo.caption) caption.value = photo.caption;
          existing.querySelector('[data-album-remove]').disabled = Boolean(form.dataset.uploading);
          if (list.children[index] !== existing) list.insertBefore(existing, list.children[index] || null);
          return;
        }
        const item = section.querySelector('[data-album-photo-template]').content.firstElementChild.cloneNode(true);
        const image = item.querySelector('img');
        image.src = photo.path + '?variant=thumbnail';
        image.srcset = `${photo.path}?variant=thumbnail 1x, ${photo.path} 2x`;
        const open = item.querySelector('[data-album-photo]');
        open.href = photo.path;
        open.setAttribute('hx-post', '/post/album-preview?photo=' + encodeURIComponent(photo.path.slice('/images/'.length)));
        const remove = item.querySelector('[data-album-remove]');
        remove.disabled = Boolean(form.dataset.uploading);
        item.querySelector('[data-album-caption]').value = photo.caption;
        cards.set(photo.path, item);
        list.insertBefore(item, list.children[index] || null);
        window.htmx?.process(item);
      });
      updatePositions();
      updateRecovery();
    }

    function read() {
      removed = [];
      updateRecovery();
      const next = [];
      for (const line of source.value.split(/\r?\n/).filter(line => line.trim())) {
        const match = photoLine.exec(line);
        if (!match || next.length >= 50 || next.some(photo => photo.path === match[2])) {
          source.hidden = false;
          section.querySelector('[data-album-source-label]').hidden = false;
          section.querySelector('.album-editor-controls').hidden = true;
          list.replaceChildren();
          setMediaStatus(status, 'Some album entries are invalid. Correct the album field before adding photos.', true);
          return;
        }
        next.push({caption: match[1].replace(/\\(.)/g, '$1'), path: match[2]});
      }
      photos = next;
      source.hidden = true;
      section.querySelector('[data-album-source-label]').hidden = true;
      section.querySelector('.album-editor-controls').hidden = false;
      render();
      setMediaStatus(status, '');
    }

    function add(paths) {
      const selected = [...new Set(paths)].filter(path => !photos.some(photo => photo.path === path));
      if (photos.length + selected.length > 50) throw new Error('Choose at most 50 photos for the album.');
      if (selected.length === 0) return;
      photos.push(...selected.map(path => ({path, caption: ''})));
      serialize();
      render();
      if (!form.dataset.uploading) setMediaStatus(status, `${selected.length} ${selected.length === 1 ? 'photo added' : 'photos added'}. Save to apply changes.`);
    }

    async function upload(files) {
      if (!section.isConnected || form.dataset.uploading || uploadStorageFull(form)) return;
      if (photos.length + files.length > 50) {
        const remaining = 50 - photos.length;
        setMediaStatus(status, remaining ? `You can add ${remaining} more ${remaining === 1 ? 'photo' : 'photos'}. Choose fewer files.` : 'The album is full. Remove a photo before adding more.', true);
        return;
      }
      setMediaStatus(status, '');
      progress.hidden = false;
      const failed = [];
      const before = photos.length;
      let interrupted;
      try {
        await runFormUpload(form, async () => {
          for (let index = 0; index < files.length; index++) {
            if (!section.isConnected) return;
            if (uploadStorageFull(form)) {
              interrupted = files.slice(index);
              break;
            }
            const file = files[index];
            progress.textContent = `Uploading ${index + 1} of ${files.length}…`;
            progress.title = file.name;
            try {
              const path = await uploadImage(file, form);
              if (!section.isConnected) return;
              add([path]);
            } catch (error) {
              failed.push({file, error});
              // A rejected image must not prevent later valid files from being
              // added. Authentication and service failures pause the remaining batch.
              if (!error.status || error.status >= 500 || [401, 403, 429].includes(error.status)) {
                interrupted = files.slice(index + 1);
                break;
              }
            }
          }
        });
      } finally {
        progress.hidden = true;
        progress.textContent = '';
        progress.removeAttribute('title');
      }
      if (!section.isConnected) return;
      const added = photos.length - before;
      if (failed.length === 0 && !interrupted?.length) {
        const duplicate = files.length - added;
        setMediaStatus(status, added === 0 ? 'Those photos are already in the album.' : `${added} ${added === 1 ? 'photo added' : 'photos added'}.${duplicate ? ' Other selected photos are already in the album.' : ''} Save to apply changes.`);
        return;
      }
      // Keep successful uploads and retry only failed or unattempted files.
      const remaining = [...failed.map(result => result.file), ...(interrupted || [])];
      if (uploadStorageFull(form)) {
        setMediaStatus(status, `${added} added to the album. ${remaining.length} not uploaded.`);
        return;
      }
      const retry = () => upload(remaining);
      const error = failed.find(result => ['authentication_required', 'verification_required'].includes(result.error.code))?.error || failed[0].error;
      showUploadFailure(status, {...error, message: `${added} ${added === 1 ? 'photo added' : 'photos added'}. ${remaining.length} not uploaded.`}, retry, 'Photos already added are kept.');
      const failures = section.querySelector('[data-album-upload-errors]').content.firstElementChild.cloneNode(true);
      const failure = failures.firstElementChild;
      failure.remove();
      for (const {file, error} of failed) {
        const item = failure.cloneNode(true);
        item.textContent = file.name + ': ' + error.message;
        failures.append(item);
      }
      if (interrupted?.length) {
        const item = failure.cloneNode(true);
        item.textContent = interrupted.length + ' remaining photos were not attempted.';
        failures.append(item);
      }
      status.append(failures);
      if (!status.querySelector('[data-upload-retry]')) {
        const button = document.querySelector('#upload-retry-template').content.firstElementChild.cloneNode(true);
        button.textContent = 'Retry remaining uploads';
        button.addEventListener('click', retry);
        status.append(button);
      }
    }

    section.addEventListener('keydown', event => {
      if (!event.target.matches('[data-album-caption]') || event.key !== 'Enter' || event.isComposing) return;
      event.preventDefault();
      event.target.blur();
    });
    section.addEventListener('focusout', event => {
      if (!event.target.matches('[data-album-caption]')) return;
      event.target.scrollTop = event.target.scrollLeft = 0;
    });
    section.addEventListener('input', event => {
      if (!event.target.matches('[data-album-caption]')) return;
      const index = Number(event.target.closest('[data-album-index]').dataset.albumIndex);
      // Captions wrap while editing, but the album format keeps one photo per line.
      if (/[\r\n]/.test(event.target.value)) {
        const position = event.target.value.slice(0, event.target.selectionStart).replace(/[\r\n]+/g, ' ').length;
        event.target.value = event.target.value.replace(/[\r\n]+/g, ' ');
        event.target.setSelectionRange(position, position);
      }
      photos[index].caption = event.target.value;
      const preview = list.children[index].querySelector('[data-album-photo]');
      preview.dataset.caption = photos[index].caption;
      preview.querySelector('img').alt = photos[index].caption || 'Photo ' + (index + 1);
      serialize();
    });
    section.addEventListener('click', event => {
      if (form.dataset.uploading) return;
      event.target.closest('[data-album-upload], [data-album-browse]')?.focus({preventScroll: true});
      if (event.target.closest('[data-album-reorder]') && photos.length > 1) {
        const snapshot = source.value;
        openAlbumOrder(photos, snapshot, ordered => {
          if (!section.isConnected || form.dataset.uploading) return;
          if (source.value !== snapshot) {
            setMediaStatus(status, 'The album changed while Reorder was open. Reopen Reorder to use the latest photos.', true);
            return;
          }
          photos = ordered;
          serialize();
          render();
          setMediaStatus(status, 'Photo order updated. Save to apply changes.');
        }, section.querySelector('[data-album-reorder]'));
        return;
      }
      if (event.target.closest('[data-album-upload]')) input.click();
      if (event.target.closest('[data-album-browse]')) {
        if (photos.length >= 50) {
          setMediaStatus(status, 'Remove a photo before adding more. Albums hold up to 50 photos.', true);
          return;
        }
        openMediaLibrary(paths => {
          if (!section.isConnected || form.dataset.uploading) return;
          try { add(paths); } catch (error) { setMediaStatus(status, error.message, true); }
        }, {multiple: true, excluded: photos.map(photo => photo.path), limit: 50 - photos.length});
      }
      const undo = event.target.closest('[data-album-undo]');
      if (undo && removed.length) {
        if (photos.length >= 50) { setMediaStatus(status, 'The album already has 50 photos.', true); return; }
        const entry = removed.pop();
        const index = Math.min(entry.index, photos.length);
        photos.splice(index, 0, entry.photo);
        serialize();
        render();
        const item = list.children[index];
        const focus = item?.querySelector('[data-album-remove]');
        focus?.focus();
        setMediaStatus(status, 'Photo restored. Save to apply changes.');
        return;
      }
      const button = event.target.closest('[data-album-remove]');
      if (!button) return;
      const index = Number(button.closest('[data-album-index]').dataset.albumIndex);
      removed.push({photo: photos.splice(index, 1)[0], index});
      if (removed.length > 50) removed.shift();
      serialize();
      render();
      const next = list.children[Math.min(index, photos.length - 1)];
      (next?.querySelector('[data-album-remove]') || section.querySelector('[data-album-add]')).focus({preventScroll: true});
      setMediaStatus(status, '');
    });
    section.querySelector('[data-album-files]').addEventListener('change', event => {
      const files = [...event.target.files];
      event.target.value = '';
      if (files.length) upload(files);
    });
    form.addEventListener('blog:uploads-finished', render);
    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => photos.find(photo => photo.caption.trim())?.caption,
      normalize: value => value.split(/\r?\n/).filter(line => line.trim()).join('\n'),
      snapshot: () => ({source: source.value, removed: [...removed]}),
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy.source; read(); removed = copy.removed; updateRecovery(); },
      focus: () => (source.hidden ? section.querySelector('[data-album-upload]:enabled, [data-album-browse]:enabled, [data-album-reorder]:enabled') : source)?.focus()
    });
    editors.set(section, true);
    read();
  });
}

initializeComponentPanels(initialize);
