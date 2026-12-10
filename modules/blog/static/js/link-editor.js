import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {openMediaLibrary, uploadImage, runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull, updateUploadStorage} from './media.js';
import {markField} from './forms.js';

const initialized = new WeakSet();
const imageID = /^[a-f0-9]{64}\.(png|jpeg|gif)$/;

function validSource(value) {
  return value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).every(key => ['url', 'title', 'description', 'siteName', 'imageID', 'hideImage'].includes(key)) && ['url', 'title', 'description', 'siteName', 'imageID'].every(key => value[key] === undefined || typeof value[key] === 'string') &&
    (value.hideImage === undefined || typeof value.hideImage === 'boolean') && (!value.imageID || imageID.test(value.imageID));
}

function initialize(root) {
  root.querySelectorAll('[data-link-editor]').forEach(section => {
    if (initialized.has(section)) return;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const form = source.form;
    const controls = section.querySelector('[data-link-controls]');
    const status = section.querySelector('[data-link-status]');
    const fields = Object.fromEntries([...controls.querySelectorAll('[data-link-field]')].map(input => [input.dataset.linkField, input]));
    const fetchButton = controls.querySelector('[data-link-fetch]');
    const preview = controls.querySelector('[data-link-preview]');
    const card = preview.querySelector('a');
    const domain = card.querySelector('.link-preview-domain');
    const title = card.querySelector('.link-preview-title');
    const description = card.querySelector('.link-preview-description');
    const site = card.querySelector('.link-preview-site');
    const image = card.querySelector('img');
    const toggle = controls.querySelector('[data-link-image-toggle]');
    const showImage = toggle.querySelector('input');
    const uploadInput = controls.querySelector('[data-link-file]');
    const uploadButton = controls.querySelector('[data-link-upload]');
    const removeImage = controls.querySelector('[data-link-remove-image]');
    let link = {};
    let request;
    const lifetime = new AbortController();
    for (const [key, input] of Object.entries(fields)) {
      input.addEventListener('input', () => {
        link[key] = input.value;
        markField(input, false);
        serialize();
        render();
      });
    }
    fetchButton.addEventListener('click', () => {
      if (!fields.url.reportValidity()) return;
      if (link.title || link.description || link.siteName || link.imageID) {
        const message = uploadStorageFull(form) ? 'Fetching again replaces the title, description, and site name. Your image and post text stay as they are.' :
          'Fetching again replaces the title, description, site name, and image. Your post text stays as it is.';
        window.blogConfirm({title: 'Replace preview details?', message, action: 'Replace details', cancel: 'Keep editing'}, fetchPreview);
      } else fetchPreview();
    });
    showImage.addEventListener('change', () => { link.hideImage = !showImage.checked; serialize(); render(); });
    uploadButton.addEventListener('click', () => uploadInput.click());
    uploadButton.disabled = uploadInput.disabled = uploadStorageFull(form);
    uploadInput.addEventListener('change', () => {
      const file = uploadInput.files[0];
      uploadInput.value = '';
      if (!file || uploadStorageFull(form)) return;
      runFormUpload(form, async () => {
        try {
          const path = await uploadImage(file, form);
          if (!section.isConnected) return;
          link.imageID = path.split('/').pop();
          link.hideImage = false;
          serialize(); render();
          setMediaStatus(status, 'Image added. Save to apply changes.');
        } catch (error) { if (section.isConnected) showUploadFailure(status, error, () => uploadButton.click()); }
      });
    });
    controls.querySelector('[data-link-browse]')?.addEventListener('click', () => openMediaLibrary(path => {
      if (!section.isConnected) return;
      link.imageID = path.split('/').pop(); link.hideImage = false;
      serialize(); render();
    }));
    removeImage.addEventListener('click', () => { delete link.imageID; delete link.hideImage; serialize(); render(); });

    function serialize() {
      source.value = Object.values(link).some(value => value) ? JSON.stringify(link) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function render() {
      fetchButton.textContent = link.title ? 'Refresh preview' : 'Fetch preview';
      toggle.hidden = removeImage.hidden = !link.imageID;
      showImage.checked = !link.hideImage;
      let destination;
      try { destination = new URL(link.url); } catch { /* Invalid or incomplete URL. */ }
      preview.hidden = !destination || !['http:', 'https:'].includes(destination.protocol) || Boolean(destination.username || destination.password);
      image.hidden = preview.hidden || !link.imageID || Boolean(link.hideImage);
      if (image.hidden) image.removeAttribute('src');
      else {
        const path = '/images/' + link.imageID + '?variant=thumbnail';
        if (image.getAttribute('src') !== path) image.src = path;
      }
      if (preview.hidden) { card.removeAttribute('href'); return; }
      card.href = destination.href;
      domain.textContent = destination.hostname;
      title.textContent = link.title || destination.hostname;
      description.textContent = link.description || '';
      description.hidden = !link.description;
      site.textContent = link.siteName || '';
      site.hidden = !link.siteName;
    }

    function read() {
      request?.abort();
      try {
        const next = source.value.trim() ? JSON.parse(source.value) : {};
        if (!validSource(next)) throw new Error();
        link = next;
      } catch {
        source.hidden = false;
        section.querySelector('[data-link-source-label]').hidden = false;
        controls.hidden = true;
        controls.disabled = true;
        setMediaStatus(status, 'The link preview source is invalid. Correct it before saving.', true);
        return;
      }
      source.hidden = true;
      section.querySelector('[data-link-source-label]').hidden = true;
      controls.hidden = false;
      controls.disabled = section.hidden;
      for (const [key, input] of Object.entries(fields)) input.value = link[key] || '';
      render();
      setMediaStatus(status, '');
    }

    async function fetchPreview() {
      if (!section.isConnected || form.dataset.uploading) return;
      const before = source.value;
      const url = fields.url.value.trim();
      request?.abort();
      request = new AbortController();
      const active = request;
      await runFormUpload(form, async () => {
        setMediaStatus(status, 'Fetching preview…');
        try {
          const body = new URLSearchParams({url});
          const metadataOnly = uploadStorageFull(form);
          if (metadataOnly) body.set('image', 'false');
          const response = await fetch('/post/link-preview', {method: 'POST', body, signal: active.signal, redirect: 'error'});
          updateUploadStorage(form, response);
          if (!(response.headers.get('Content-Type') || '').includes('application/json')) throw new Error('Unable to fetch this preview. You can enter the details yourself.');
          const result = await response.json();
          if (!response.ok) throw Object.assign(new Error(result.error || 'Unable to fetch this preview.'), {code: result.code});
          if (!validSource(result.link) || new URL(result.link.url).href !== new URL(url).href) throw new Error('Unable to read the preview. You can enter the details yourself.');
          if (!section.isConnected || active.signal.aborted) return;
          if (source.value !== before) { setMediaStatus(status, 'Your details changed while the preview loaded. Fetch again to replace them.'); return; }
          const keepImage = !result.link.imageID && link.imageID && (metadataOnly || result.warning);
          if (keepImage) {
            result.link.imageID = link.imageID;
            result.link.hideImage = link.hideImage;
          }
          link = result.link;
          serialize(); read();
          setMediaStatus(status, keepImage && result.warning ? 'Preview details refreshed. Your existing image was kept.' : result.warning || 'Preview ready. Edit the details or save.');
        } catch (error) {
          if (section.isConnected && !active.signal.aborted) {
            showUploadFailure(status, error, fetchPreview);
            const retry = status.querySelector('[data-upload-retry]');
            if (retry) retry.textContent = 'Retry preview';
          }
        }
      });
    }

    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => fields.title.value,
      normalize: value => jsonComponentValue(value, {strings: ['description', 'siteName', 'imageID'], flags: ['hideImage']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy; read(); },
      focus: () => (source.hidden ? fields.url : source).focus()
    });
    document.addEventListener('htmx:before:cleanup', event => {
      if (event.target.contains?.(form)) { request?.abort(); lifetime.abort(); }
    }, {signal: lifetime.signal});
    read();
  });
}

initializeComponentPanels(initialize);
