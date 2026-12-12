import {initializeComponentPanels, registerComponent, jsonComponentValue} from './post-components.js';
import {markField} from './forms.js';
import {bindMetadataFetch} from './metadata-fetch.js';

const initialized = new WeakSet();

function validSource(value) {
  return value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).every(key => ['url', 'title', 'caption'].includes(key) && typeof value[key] === 'string');
}

function initialize(root) {
  for (const section of root.querySelectorAll('[data-video-editor]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('textarea[name]');
    const controls = section.querySelector('[data-video-controls]');
    const label = section.querySelector('[data-video-source-label]');
    const sourceError = section.querySelector('[data-video-source-error]');
    const fields = [...controls.querySelectorAll('[data-video-field]')];
    const [url, title, caption] = fields;
    const fetchButton = section.querySelector('[data-video-fetch]');
    const labelFetch = () => { fetchButton.textContent = title.value || caption.value ? 'Refresh details' : 'Fetch details'; };
    const fetchDetails = bindMetadataFetch(section, {
      url, source,
      confirmation: () => title.value.trim() || caption.value.trim() ? {
        title: 'Replace video details?', message: 'Fetching again replaces the title and caption when the source provides them.',
        action: 'Replace details', cancel: 'Keep editing'
      } : null,
      apply: values => {
        if (values.title) title.value = values.title;
        if (values.description) caption.value = values.description;
        serialize();
        labelFetch();
      },
      retry: 'Retry details',
      failure: 'Unable to fetch video details. Try again or enter them yourself.'
    });

    function serialize() {
      const value = Object.fromEntries(fields.map(input => [input.dataset.videoField, input.value]));
      source.value = Object.values(value).some(text => text.trim()) ? JSON.stringify(value) : '';
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }

    function read() {
      fetchDetails.reset();
      let value;
      try {
        value = source.value.trim() ? JSON.parse(source.value) : {};
        if (!validSource(value)) throw new Error();
      } catch {
        source.hidden = label.hidden = false;
        controls.hidden = controls.disabled = true;
        sourceError.hidden = false;
        return;
      }
      for (const field of fields) field.value = value[field.dataset.videoField] || '';
      labelFetch();
      source.hidden = label.hidden = true;
      sourceError.hidden = true;
      controls.hidden = false;
      controls.disabled = section.hidden;
    }

    for (const field of fields) {
      field.addEventListener('input', () => {
        fetchDetails.clear();
        markField(field, false);
        serialize();
        labelFetch();
      });
    }
    source.addEventListener('change', read);
    registerComponent(section, {
      label: () => title.value,
      normalize: value => jsonComponentValue(value, {strings: ['title', 'caption']}),
      snapshot: () => source.value,
      clear: () => { source.value = ''; read(); },
      restore: copy => { source.value = copy; read(); },
      focus: () => (source.hidden ? fields[0] : source).focus()
    });
    read();
  }
}

initializeComponentPanels(initialize);
