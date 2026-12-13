import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {setMediaStatus, uploadStorageFull, updateUploadStorage} from './media.js';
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
    const sourceLabel = section.querySelector('[data-link-source-label]');
    const sourceError = section.querySelector('[data-link-source-error]');
    const controls = section.querySelector('[data-link-controls]');
    const status = section.querySelector('[data-image-status]');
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
    const imageValue = controls.querySelector('[data-image-value]');
    const removeImage = controls.querySelector('[data-image-reset]');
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
        if ((retained || imageId) !== imageValue.value) setMediaStatus(status, '');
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
    imageValue.addEventListener('input', () => {
      const restoreFocus = !imageValue.value && document.activeElement === removeImage;
      fetchPreview.clear();
      if (imageValue.value) link.imageID = imageValue.value;
      else delete link.imageID;
      delete link.hideImage;
      serialize(); render();
      if (restoreFocus) {
        const browse = controls.querySelector('[data-media-browse]:enabled');
        const upload = controls.querySelector('[data-image-upload]:enabled');
        (browse?.getClientRects().length ? browse : upload || fields.url).focus({preventScroll: true});
      }
    });

    function serialize() {
      source.value = Object.values(link).some(value => value) ? JSON.stringify(link) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function render() {
      imageValue.value = link.imageID || '';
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
      setMediaStatus(status, '');
      try {
        const next = source.value.trim() ? JSON.parse(source.value) : {};
        if (!validSource(next)) throw new Error();
        link = next;
      } catch {
        source.hidden = sourceLabel.hidden = sourceError.hidden = false;
        controls.hidden = controls.disabled = true;
        return;
      }
      source.hidden = sourceLabel.hidden = sourceError.hidden = true;
      controls.hidden = false;
      controls.disabled = section.hidden;
      for (const [key, input] of Object.entries(fields)) input.value = link[key] || '';
      render();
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
