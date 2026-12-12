import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {openMediaLibrary, uploadImage, runFormUpload, setMediaStatus, showUploadFailure, uploadStorageFull, updateUploadStorage} from './media.js';
import {markField} from './forms.js';
import {bindMetadataFetch} from './metadata-fetch.js';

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
    const hasDetails = () => link.title || link.description || link.siteName || link.imageID;
    const fetchPreview = bindMetadataFetch(section, {
      url: fields.url, source,
      confirmation: () => hasDetails() ? {
        title: 'Replace preview details?',
        message: uploadStorageFull(form) ? 'Fetching again replaces the title, description, and site name. Your image and post text stay as they are.' :
          'Fetching again replaces the title, description, site name, and image. Your post text stays as it is.',
        action: 'Replace details', cancel: 'Keep editing'
      } : null,
      parameters: () => uploadStorageFull(form) ? {image: 'false'} : {},
      onResponse: response => updateUploadStorage(form, response),
      apply: ({title, description, siteName, imageId, keepImage, keptImageMessage}, feedback) => {
        const retained = !imageId && keepImage && link.imageID;
        link = {url: link.url, title, description, siteName, imageID: retained || imageId, hideImage: Boolean(retained && link.hideImage)};
        for (const [key, input] of Object.entries(fields)) input.value = link[key] || '';
        serialize();
        render();
        if (retained && keptImageMessage) feedback.querySelector('[data-metadata-result]').textContent = keptImageMessage;
      },
      retry: 'Retry preview',
      failure: 'Unable to fetch this preview. Try again or enter the details yourself.'
    });
    for (const [key, input] of Object.entries(fields)) {
      input.addEventListener('input', () => {
        fetchPreview.clear();
        link[key] = input.value;
        markField(input, false);
        serialize();
        render();
      });
    }
    showImage.addEventListener('change', () => { fetchPreview.clear(); link.hideImage = !showImage.checked; serialize(); render(); });
    uploadButton.addEventListener('click', () => uploadInput.click());
    uploadButton.disabled = uploadInput.disabled = uploadStorageFull(form);
    uploadInput.addEventListener('change', () => {
      const file = uploadInput.files[0];
      uploadInput.value = '';
      if (!file || uploadInput.matches(':disabled') || uploadStorageFull(form)) return;
      runFormUpload(form, async () => {
        try {
          const path = await uploadImage(file, form);
          if (!section.isConnected) return;
          fetchPreview.clear();
          link.imageID = path.split('/').pop();
          link.hideImage = false;
          serialize(); render();
          setMediaStatus(status, 'Image added. Save to apply changes.');
        } catch (error) { if (section.isConnected) showUploadFailure(status, error, () => uploadButton.click()); }
      });
    });
    controls.querySelector('[data-link-browse]')?.addEventListener('click', () => openMediaLibrary(path => {
      if (!section.isConnected) return;
      fetchPreview.clear();
      link.imageID = path.split('/').pop(); link.hideImage = false;
      serialize(); render();
    }));
    removeImage.addEventListener('click', () => { fetchPreview.clear(); delete link.imageID; delete link.hideImage; serialize(); render(); });

    function serialize() {
      source.value = Object.values(link).some(value => value) ? JSON.stringify(link) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function render() {
      fetchButton.textContent = hasDetails() ? 'Refresh preview' : 'Fetch preview';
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
      fetchPreview.reset();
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

    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => fields.title.value,
      normalize: value => jsonComponentValue(value, {strings: ['description', 'siteName', 'imageID'], flags: ['hideImage']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy; read(); },
      focus: () => (source.hidden ? fields.url : source).focus()
    });
    read();
  });
}

initializeComponentPanels(initialize);
