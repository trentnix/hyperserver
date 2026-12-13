import {runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull} from './media.js';
import {markField} from './forms.js';
import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {requestFiles, validEntry, openFileLibrary, sizeLabel} from './file-picker.js';
import {bindSingleFileUpload} from './single-file-upload.js';

const initialized = new WeakSet();

function initialize(root) {
  root.querySelectorAll('[data-downloads-editor]').forEach(section => {
    if (initialized.has(section)) return;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const maxFiles = Number(section.dataset.maxFiles);
    const pdfOnly = section.dataset.postComponent === 'pdf-preview';
    const accepts = entry => validEntry(entry) && (!pdfOnly || entry.id.endsWith('.pdf'));
    const limitMessage = pdfOnly ? 'Choose one PDF for the viewer.' : 'Choose at most 20 files for this component.';
    const form = source.form;
    const input = section.querySelector('[data-download-files]');
    input.disabled = uploadStorageFull(form);
    const uploadButton = section.querySelector('[data-download-upload]');
    const browseButton = section.querySelector('[data-download-browse]');
    const list = section.querySelector('[data-downloads-list]');
    const status = section.querySelector('[data-downloads-status]');
    const recovery = section.querySelector('[data-downloads-recovery]');
    const pdfRow = section.querySelector('[data-pdf-document-row]');
    let entries = [];
    let removed = [];
    const rows = new WeakMap();
    const clearUpload = pdfOnly ? bindSingleFileUpload(section, {input, button: uploadButton, status, apply: add}) : null;

    function serialize() {
      source.value = entries.length ? JSON.stringify(entries) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function render() {
      if (!source.hidden) return;
      const busy = Boolean(form.dataset.uploading);
      const count = section.querySelector('[data-downloads-count]');
      if (count) count.textContent = entries.length ? `${entries.length} ${entries.length === 1 ? 'file' : 'files'}` : '';
      browseButton.disabled = busy || !pdfOnly && entries.length >= maxFiles;
      uploadButton.disabled = uploadStorageFull(form) || browseButton.disabled;
      if (pdfOnly) {
        pdfRow.hidden = false;
        const metadata = pdfRow.querySelector('[data-pdf-document]');
        metadata.hidden = !entries.length;
        section.querySelector('[data-download-upload-label]').textContent = entries.length ? 'Replace PDF' : 'Upload PDF';
        if (entries.length) {
          metadata.querySelector('a').href = '/files/' + entries[0].id + '?preview=1';
          metadata.querySelector('[data-pdf-size]').textContent = sizeLabel(entries[0].size);
        }
      }
      section.querySelector('[data-component-remove]').disabled = busy;
      recovery.hidden = !removed.length;
      recovery.querySelector('span').textContent = pdfOnly ? 'PDF replaced.' : `${removed.length} ${removed.length === 1 ? 'file' : 'files'} removed.`;
      recovery.querySelector('button').disabled = busy || !pdfOnly && entries.length >= maxFiles;
      const items = entries.map(entry => {
        if (rows.has(entry)) return rows.get(entry);
        const item = section.querySelector('[data-download-row-template]').content.firstElementChild.cloneNode(true);
        const name = item.querySelector('[data-download-name]');
        name.value = entry.label;
        name.id = source.name + '-name-' + entry.id;
        const description = item.querySelector('[data-download-description]');
        description.value = entry.description || '';
        const update = () => { entry.label = name.value; entry.description = description.value; serialize(); };
        name.addEventListener('input', () => { markField(name, false); update(); });
        name.addEventListener('keydown', event => { if (event.key === 'Enter' && !event.isComposing) { event.preventDefault(); name.blur(); } });
        description.addEventListener('input', update);
        if (pdfOnly) {
          const showDownload = item.querySelector('[data-pdf-show-download]');
          showDownload.checked = !entry.hideDownload;
          showDownload.addEventListener('change', () => {
            if (showDownload.checked) delete entry.hideDownload;
            else entry.hideDownload = true;
            serialize();
          });
          const presentationTitle = item.querySelector('[data-pdf-presentation-title]');
          presentationTitle.id = source.id + '-presentation-title';
          const hint = item.querySelector('[data-pdf-presentation-help]');
          hint.id = source.id + '-presentation-help';
          const presentation = item.querySelector('[data-pdf-presentation-toggle]');
          presentation.checked = Boolean(entry.presentation);
          presentation.setAttribute('aria-labelledby', presentationTitle.id);
          presentation.setAttribute('aria-describedby', hint.id);
          presentation.addEventListener('change', () => {
            if (presentation.checked) entry.presentation = true;
            else delete entry.presentation;
            serialize();
          });
          rows.set(entry, item);
          return item;
        }
        const badge = item.querySelector('.download-type');
        badge.textContent = entry.id.split('.').pop().toUpperCase();
        badge.href = '/files/' + entry.id;
        item.querySelector('[data-download-size]').textContent = sizeLabel(entry.size);
        for (const move of item.querySelectorAll('[data-direction]')) {
          const direction = move.dataset.direction;
          const delta = direction === 'up' ? -1 : 1;
          move.addEventListener('click', () => {
            if (form.dataset.uploading) return;
            const index = entries.indexOf(entry);
            const target = index + delta;
            if (index < 0 || target < 0 || target >= entries.length) return;
            [entries[index], entries[target]] = [entries[target], entries[index]];
            serialize(); render();
            (list.children[target].querySelector(`button[data-direction="${direction}"]:not(:disabled)`) || list.children[target].querySelector('input')).focus();
          });
        }
        const remove = item.querySelector('[data-download-remove]');
        remove.addEventListener('click', () => {
          if (form.dataset.uploading) return;
          const index = entries.indexOf(entry);
          if (index < 0) return;
          removed.push({entry: entries.splice(index, 1)[0], index});
          serialize(); render();
          const next = list.children[Math.min(index, entries.length - 1)];
          (next?.querySelector('input') || (uploadButton.disabled ? browseButton : uploadButton)).focus();
          setMediaStatus(status, 'File removed. Save to apply changes.');
        });
        rows.set(entry, item);
        return item;
      });
      for (const item of [...list.children]) {
        if (!items.includes(item)) item.remove();
      }
      items.forEach((item, index) => {
        if (list.children[index] !== item) list.insertBefore(item, list.children[index] || null);
        item.querySelector('input').setAttribute('aria-label', 'Name for ' + entries[index].label);
        item.querySelector('.download-type')?.setAttribute('aria-label', 'Download ' + entries[index].label);
        for (const action of item.querySelectorAll('button')) {
          const direction = action.dataset.direction;
          action.disabled = busy || direction === 'up' && index === 0 || direction === 'down' && index === entries.length - 1;
          action.setAttribute('aria-label', direction ? `Move ${entries[index].label} ${direction}` : 'Remove ' + entries[index].label);
        }
      });
    }

    function read() {
      clearUpload?.();
      try {
        const next = source.value.trim() ? JSON.parse(source.value) : [];
        if (!Array.isArray(next) || next.length > maxFiles || !next.every(accepts) || new Set(next.map(entry => entry.id)).size !== next.length) throw new Error();
        entries = next;
      } catch {
        source.hidden = false;
        section.querySelector('[data-downloads-source-label]').hidden = false;
        section.querySelector('.downloads-controls').hidden = true;
        if (pdfRow) pdfRow.hidden = true;
        list.replaceChildren();
        setMediaStatus(status, 'Some file entries are invalid. Correct the source before adding files.', true);
        return;
      }
      source.hidden = true;
      section.querySelector('[data-downloads-source-label]').hidden = true;
      section.querySelector('.downloads-controls').hidden = false;
      removed = [];
      render();
      setMediaStatus(status, '');
    }

    function add(values) {
      if (!Array.isArray(values) || !values.every(accepts)) throw new Error('Invalid file response. Try again.');
      const next = values.filter(entry => !entries.some(current => current.id === entry.id));
      if (pdfOnly) {
        if (next.length > 1) throw new Error(limitMessage);
        if (!next.length) return;
        const previous = entries[0];
        removed = previous ? [{entry: previous, index: 0}] : [];
        entries = [previous ? {...previous, id: next[0].id, size: next[0].size} : next[0]];
      } else {
        if (entries.length + next.length > maxFiles) throw new Error(limitMessage);
        entries.push(...next);
        removed = removed.filter(value => !entries.some(entry => entry.id === value.entry.id));
      }
      serialize(); render();
    }

    async function upload(files) {
      if (!section.isConnected || form.dataset.uploading || uploadStorageFull(form)) return;
      if (files.length + entries.length > maxFiles) { setMediaStatus(status, limitMessage, true); return; }
      await runFormUpload(form, async () => {
        const failed = [];
        let lastError;
        for (let index = 0; index < files.length; index++) {
          if (!section.isConnected) return;
          if (uploadStorageFull(form)) {
            failed.push(...files.slice(index));
            break;
          }
          setMediaStatus(status, `Uploading ${index + 1} of ${files.length}: ${files[index].name}`);
          try {
            if (files[index].size > 33554432) throw new Error('Choose a file of at most 32 MiB.');
            const data = new FormData();
            data.append('file', files[index]);
            const entry = await requestFiles('/post/files/upload', {method: 'POST', body: data}, form);
            if (!section.isConnected) return;
            add([entry]);
          } catch (error) {
            lastError = error;
            failed.push(files[index]);
            if (error.status === 0 || error.status >= 500 || [401, 403, 429].includes(error.status) || ['authentication_required', 'verification_required', 'access_denied', 'invalid_response'].includes(error.code)) {
              failed.push(...files.slice(index + 1));
              break;
            }
          }
        }
        if (!failed.length) { setMediaStatus(status, 'Files added. Save to apply changes.'); return; }
        if (uploadStorageFull(form)) {
          setMediaStatus(status, 'Not added: ' + failed.map(file => file.name).join(', '));
          return;
        }
        const retry = () => upload(failed);
        showUploadFailure(status, lastError, retry, 'Files already added and your edits are preserved.');
        const errors = section.querySelector('[data-download-upload-errors]').content.firstElementChild.cloneNode(true);
        errors.textContent = 'Not added: ' + failed.map(file => file.name).join(', ');
        status.append(errors);
        if (!status.querySelector('[data-upload-retry]')) {
          const retryButton = document.getElementById('upload-retry-template').content.firstElementChild.cloneNode(true);
          retryButton.textContent = 'Retry remaining uploads';
          retryButton.addEventListener('click', retry);
          status.append(retryButton);
        }
      });
    }

    if (!pdfOnly) {
      uploadButton.addEventListener('click', () => input.click());
      input.addEventListener('change', () => {
        const files = [...input.files];
        input.value = '';
        if (files.length) upload(files);
      });
    }
    browseButton.addEventListener('click', () => openFileLibrary(entries, values => {
      add(values);
      clearUpload?.();
    }, status, form, {maxFiles, extension: pdfOnly ? 'pdf' : ''}));
    section.querySelector('[data-download-undo]').addEventListener('click', () => {
      if (form.dataset.uploading || !removed.length || !pdfOnly && entries.length >= maxFiles) return;
      clearUpload?.();
      const value = removed.pop();
      if (pdfOnly) entries = [value.entry];
      else entries.splice(Math.min(value.index, entries.length), 0, value.entry);
      serialize(); render();
      if (pdfOnly) list.querySelector('input')?.focus();
      setMediaStatus(status, pdfOnly ? 'PDF restored. Save to apply changes.' : 'File restored. Save to apply changes.');
    });
    form.addEventListener('blog:uploads-finished', render);
    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => entries[0]?.label,
      normalize: value => jsonComponentValue(value, {strings: ['description'], flags: ['hideDownload', 'presentation'], empty: '[]'}),
      snapshot: () => ({source: source.value, removed: [...removed]}),
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy.source; read(); removed = copy.removed; render(); },
      focus: () => (source.hidden ? (uploadButton.disabled ? browseButton : uploadButton) : source).focus()
    });
    read();
  });
}

initializeComponentPanels(initialize);
