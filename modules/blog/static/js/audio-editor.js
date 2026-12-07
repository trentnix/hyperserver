import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull} from './media.js';
import {requestFiles, validEntry, openFileLibrary, sizeLabel} from './file-picker.js';
import {refreshCompactMarkdownEditors} from './markdown-editor.js';

const initialized = new WeakSet();
const filenamesByEditor = new WeakMap();

function editorFilenames(form) {
  const existing = filenamesByEditor.get(form);
  if (existing) return existing;
  const entries = form.querySelector('[data-audio-filenames]')?.content.children || [];
  const names = new Map(Array.from(entries, node => [node.dataset.fileId, node.textContent]));
  const lookups = new Map();
  const lifetime = new AbortController();
  document.addEventListener('htmx:before:cleanup', event => {
    if (!event.target.contains?.(form)) return;
    for (const player of form.querySelectorAll('[data-audio-editor] audio')) player.pause();
    lifetime.abort();
  }, {signal: lifetime.signal});
  function lookup(id) {
    if (!lookups.has(id)) {
      lookups.set(id, requestFiles('/post/files/' + id + '/name', {signal: lifetime.signal}).then(result => {
        if (!names.has(id) && typeof result?.name === 'string' && result.name) names.set(id, result.name);
        return names.get(id);
      }).catch(() => undefined));
    }
    return lookups.get(id);
  }
  const filenames = {names, lookup};
  filenamesByEditor.set(form, filenames);
  return filenames;
}

function validAudio(value) {
  return value && typeof value === 'object' && !Array.isArray(value) &&
    /^[a-f0-9]{64}\.mp3$/.test(value.id) && Number.isSafeInteger(value.size) && value.size > 0 && value.size <= 33554432 &&
    Object.entries(value).every(([key, field]) => {
      if (key === 'id' || key === 'size') return true;
      if (key === 'hideDownload') return typeof field === 'boolean';
      const limit = {title: 240, description: 1000, transcript: 20000}[key];
      return limit && typeof field === 'string' && [...field].length <= limit;
    });
}

function initialize(root) {
  for (const section of root.querySelectorAll('[data-audio-editor]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const form = source.form;
    const controls = section.querySelector('[data-audio-controls]');
    const fields = section.querySelector('[data-audio-fields]');
    const status = section.querySelector('[data-audio-status]');
    const uploadButton = section.querySelector('[data-audio-upload]');
    const browseButton = section.querySelector('[data-audio-browse]');
    const input = section.querySelector('[data-audio-file]');
    input.disabled = uploadStorageFull(form);
    const player = section.querySelector('audio');
    const recovery = section.querySelector('[data-audio-recovery]');
    const texts = [...fields.querySelectorAll('[data-audio-field]')];
    const download = fields.querySelector('[data-audio-download]');
    const name = section.querySelector('[data-audio-name]');
    const {names: filenames, lookup} = editorFilenames(form);
    let filenameRequest;
    let value = null;
    let previous;

    function showFilename() {
      const id = value?.id;
      name.textContent = id ? filenames.get(id) || 'Selected MP3' : '';
      if (!id || filenames.has(id)) return;
      // Browser copies keep the media ID, not the filename.
      const request = lookup(id);
      if (filenameRequest === request) return;
      filenameRequest = request;
      request.then(filename => {
        if (!filename || !section.isConnected || !source.hidden || value?.id !== id || name.textContent === filename) return;
        name.textContent = filename;
        source.dispatchEvent(new Event('blog:component-label', {bubbles: true}));
      });
    }

    function serialize() {
      source.value = value ? JSON.stringify(value) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function render() {
      if (!source.hidden) return;
      const busy = Boolean(form.dataset.uploading);
      uploadButton.disabled = busy || uploadStorageFull(form);
      browseButton.disabled = busy;
      section.querySelector('[data-component-remove]').disabled = busy;
      uploadButton.textContent = value ? 'Replace MP3' : 'Upload MP3';
      fields.hidden = !value;
      fields.disabled = !value || section.hidden;
      refreshCompactMarkdownEditors(fields);
      recovery.hidden = !previous;
      recovery.querySelector('button').disabled = busy;
      const url = value ? '/files/' + value.id + '?preview=1' : '';
      if (player.getAttribute('src') !== url) {
        player.pause();
        if (url) player.setAttribute('src', url);
        else player.removeAttribute('src');
        player.load();
      }
      player.hidden = !value;
      section.querySelector('[data-audio-size]').textContent = value ? sizeLabel(value.size) : '';
      showFilename();
    }

    function read() {
      try {
        const next = source.value.trim() ? JSON.parse(source.value) : null;
        if (next !== null && !validAudio(next)) throw new Error();
        // Only a blank source means no file. Preserve malformed JSON such as null.
        if (next === null && source.value.trim()) throw new Error();
        value = next;
      } catch {
        source.hidden = section.querySelector('[data-audio-source-label]').hidden = false;
        controls.hidden = fields.hidden = fields.disabled = true;
        refreshCompactMarkdownEditors(fields);
        player.pause();
        player.removeAttribute('src');
        player.load();
        recovery.hidden = true;
        setMediaStatus(status, 'The audio source is invalid. Correct it before saving.', true);
        return;
      }
      source.hidden = section.querySelector('[data-audio-source-label]').hidden = true;
      controls.hidden = false;
      for (const field of texts) field.value = value?.[field.dataset.audioField] || '';
      download.checked = !value?.hideDownload;
      previous = undefined;
      render();
      setMediaStatus(status, '');
    }

    function add(entries) {
      const entry = entries[0];
      if (entries.length !== 1 || !validEntry(entry) || !entry.id.endsWith('.mp3') || entry.size <= 0) throw new Error('Choose one MP3 file.');
      filenames.set(entry.id, entry.label);
      if (value?.id === entry.id) { render(); return; }
      previous = value ? {...value} : undefined;
      value = {...value, id: entry.id, size: entry.size};
      serialize();
      render();
    }

    async function upload(file) {
      if (!section.isConnected || form.dataset.uploading || uploadStorageFull(form)) return;
      await runFormUpload(form, async () => {
        setMediaStatus(status, 'Uploading MP3…');
        try {
          if (!file.name.toLowerCase().endsWith('.mp3') || file.size > 33554432) throw new Error('Choose an MP3 of at most 32 MiB.');
          const body = new FormData();
          body.append('file', file);
          const entry = await requestFiles('/post/files/upload', {method: 'POST', body}, form);
          if (!section.isConnected) return;
          add([entry]);
          setMediaStatus(status, 'MP3 uploaded.');
        } catch (error) {
          if (section.isConnected) showUploadFailure(status, error, () => upload(file), 'Your edits are preserved.');
        }
      });
    }

    uploadButton.addEventListener('click', () => input.click());
    input.addEventListener('change', () => {
      const file = input.files[0];
      input.value = '';
      if (file) upload(file);
    });
    browseButton.addEventListener('click', () => openFileLibrary(value ? [{id: value.id}] : [], add, status, form, {maxFiles: 1, extension: 'mp3'}));
    for (const field of texts) {
      field.addEventListener('input', () => {
        if (!value) return;
        value[field.dataset.audioField] = field.value;
        serialize();
      });
      if (field.tagName === 'INPUT') field.addEventListener('keydown', event => {
        if (event.key === 'Enter' && !event.isComposing) { event.preventDefault(); field.blur(); }
      });
    }
    download.addEventListener('change', () => {
      if (!value) return;
      if (download.checked) delete value.hideDownload;
      else value.hideDownload = true;
      serialize();
    });
    recovery.querySelector('button').addEventListener('click', () => {
      if (!previous || form.dataset.uploading) return;
      value = previous;
      previous = undefined;
      serialize();
      read();
      setMediaStatus(status, 'Previous MP3 restored.');
    });
    form.addEventListener('blog:uploads-finished', render);
    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => value?.title?.trim() || filenames.get(value?.id),
      normalize: value => jsonComponentValue(value, {strings: ['title', 'description', 'transcript'], flags: ['hideDownload']}),
      snapshot: () => ({source: source.value, previous}),
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy.source; read(); previous = copy.previous; render(); },
      focus: () => (source.hidden ? (uploadButton.disabled ? browseButton : uploadButton) : source).focus()
    });
    read();
  }
}

initializeComponentPanels(initialize);
