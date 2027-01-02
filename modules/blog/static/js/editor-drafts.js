import {showFieldValidationError} from './forms.js';
import {getMarkdownEditor} from './markdown-editor.js';
import {componentValue, restoreComponentInstances} from './post-components.js';

// Recovery copies belong to this browser, not the published content. Each editor
// instance owns a key so separate tabs never overwrite one another's writing.
(() => {
  const states = new Map();
  const prefix = 'hyperserver.blog.draft.v1:';
  const lifetime = 7 * 24 * 60 * 60 * 1000;
  const maxLength = 1024 * 1024;
  const instances = form => [...form.querySelectorAll('[data-component-id] textarea[name]:enabled')];

  function snapshot(state) {
    return Object.fromEntries([...state.fields, ...instances(state.form)].filter(field => field.type !== 'radio' || field.checked)
      .map(field => [field.name, field.closest('[data-component-pending]') ? '' :
        field.type === 'checkbox' ? field.checked : getMarkdownEditor(field)?.getMarkdown() ?? field.value]));
  }
  const encoded = state => JSON.stringify(snapshot(state));
  function dirty(state) {
    if (!state.baseline) return true;
    const before = JSON.parse(state.baseline);
    const after = snapshot(state);
    for (const source of [...state.componentSources, ...instances(state.form)]) {
      if (!Object.hasOwn(before, source.name)) continue;
      before[source.name] = componentValue(source, before[source.name] || '');
      after[source.name] = componentValue(source, after[source.name] || '');
    }
    return JSON.stringify(after) !== JSON.stringify(before);
  }
  const active = state => state.form.isConnected;

  function publishBaseline(state) {
    // Rejected ordinary submissions retain a component baseline without treating
    // their other submitted fields as saved.
    const baseline = state.baseline || state.form.dataset.currentContent;
    state.form.dispatchEvent(new CustomEvent('blog:editor-baseline', {detail: baseline ? JSON.parse(baseline) : null}));
  }

  function setStatus(state, message, failed = false) {
    if (state.status.textContent !== message) state.status.textContent = message;
    state.status.classList.toggle('draft-status--error', failed);
  }

  function storageFailure(state) {
    setStatus(state, 'Recovery copy could not be saved. Keep this editor open and save your changes.', true);
  }

  // Only remove the exact copy we read. Another tab might still be editing it.
  function removeCopy(copy) {
    if (localStorage.getItem(copy.key) !== copy.raw) return false;
    localStorage.removeItem(copy.key);
    return true;
  }

  function persist(state) {
    clearTimeout(state.timer);
    try {
      const fields = dirty(state) ? snapshot(state) : null;
      const matches = copy => copy && copy.baseline === state.baseline && JSON.stringify(copy.fields) === JSON.stringify(fields);
      // Reuse the restored copy until this editor or its source changes.
      // A deliberate discard must not be undone by passive saves.
      const source = matches(state.restored?.data) ? state.restored : null;
      const stored = source && localStorage.getItem(source.key);
      let message = 'Saved locally. Use Save to apply changes.';
      if (!fields || (source && (stored === null || stored === source.raw))) {
        if (state.lastCopy) localStorage.removeItem(state.key);
        state.lastCopy = null;
        if (!fields) message = 'No unsaved changes.';
        else if (stored === null) message = 'Unsaved changes.';
      } else if (matches(state.lastCopy)) {
        if (localStorage.getItem(state.key) === null) message = 'Unsaved changes.';
      } else {
        const copy = {saved: Date.now(), baseline: state.baseline, fields};
        const raw = JSON.stringify(copy);
        if (raw.length > maxLength) throw new Error('Recovery copy too large');
        localStorage.setItem(state.key, raw);
        state.lastCopy = copy;
      }
      setStatus(state, message);
    } catch {
      storageFailure(state);
    }
  }

  // A scheduled copy may outlive publication, when Schedule is no longer offered.
  function unavailablePublication(state, copy) {
    return Object.hasOwn(copy.data.fields, 'published') &&
      ![...state.form.querySelectorAll('[name="published"]')].some(field => field.value === copy.data.fields.published);
  }

  function restoreParent(select, id) {
    select.querySelector('[data-unavailable]')?.remove();
    select.value = id;
    if (select.selectedIndex >= 0) return;
    // Keep the ID in FormData even if native validation is bypassed.
    const missing = new Option('Unavailable parent', id, false, true);
    select.add(missing);
    select.setCustomValidity('Choose an available parent or select None for a top-level page.');
    showFieldValidationError(select);
    select.addEventListener('change', () => {
      select.setCustomValidity('');
      missing.remove();
    }, {once: true});
  }

  function recoveryOptions(copies) {
    const labels = copies.map(({data}) => `${new Date(data.saved).toLocaleString()} — ${data.fields.title.trim() || 'Untitled'}`);
    const counts = new Map();
    for (const label of labels) counts.set(label, (counts.get(label) || 0) + 1);
    return labels.map((label, index) => {
      if (counts.get(label) > 1) {
        const excerpt = copies[index].data.fields.content.trim().replace(/\s+/g, ' ').slice(0, 60);
        label = `#${index + 1} · ${label}${excerpt ? ' — ' + excerpt : ''}`;
      }
      return new Option(label, copies[index].key);
    });
  }

  const selectedCopy = state => state.recoveryCopies[state.choice.selectedIndex];

  function recoveryMessage(state, message, failed = false) {
    const description = state.panel.querySelector('[data-draft-description]');
    description.textContent = message;
    description.classList.toggle('draft-status--error', failed);
    state.panel.hidden = !message;
  }

  function describeRecovery(state, message = '', failed = false) {
    const copy = selectedCopy(state);
    state.form.querySelector('[data-draft-restore]').disabled = !copy;
    state.form.querySelector('[data-draft-discard]').disabled = !copy;
    if (copy) {
      if (message) message += ' ';
      message += 'An unsaved copy from ' + new Date(copy.data.saved).toLocaleString() + ' is available.';
      if (copy.data.baseline !== state.baseline) {
        message += ' The server version or initial settings have changed. Restoring replaces the fields in this editor only.';
      }
      if (unavailablePublication(state, copy)) {
        message += ' The saved publication choice is no longer available. Your current publication setting will be kept.';
      }
    }
    recoveryMessage(state, message, failed);
  }

  // Read only this account's copies. Expired or malformed copies are not restored.
  function offerRecovery(state, {selectedKey, message = ''} = {}) {
    try {
      const copies = [];
      for (const key of Object.keys(localStorage)) {
        if (!key.startsWith(state.ownerPrefix)) continue;
        const raw = localStorage.getItem(key);
        let data;
        try { data = JSON.parse(raw); } catch { /* Invalid copies are removed below. */ }
        if (!data || !Number.isFinite(data.saved) || Date.now() - data.saved > lifetime || raw.length > maxLength) {
          localStorage.removeItem(key);
          continue;
        }
        if (!key.startsWith(state.scope) || key === state.key) continue;
        // Preserve copies from the former publication checkboxes.
        if (typeof data.fields?.published === 'boolean' || data.fields?.schedule === true) {
          data.fields.published = data.fields.schedule ? 'scheduled' : data.fields.published ? 'on' : '';
        }
        // Split copies saved by the former combined date/time control.
        if (typeof data.fields?.publishAt === 'string' && data.fields.publishDate === undefined && data.fields.publishTime === undefined) {
          [data.fields.publishDate, data.fields.publishTime = ''] = data.fields.publishAt.split('T');
        }
        if (typeof data.baseline !== 'string' || !data.fields || !state.fields.every(field =>
          field.type === 'checkbox' ? data.fields[field.name] === undefined || typeof data.fields[field.name] === 'boolean' :
            ((['previewImage', 'published', 'publishDate', 'publishTime', 'publishTimeZone', 'tags', 'componentOrder', 'seriesID', 'seriesVersion', 'seriesBaseline', 'seriesRemovalIndex'].includes(field.name) || state.componentSources.includes(field)) && data.fields[field.name] === undefined) || typeof data.fields[field.name] === 'string')) continue;
        copies.push({key, raw, data});
      }
      copies.sort((a, b) => b.data.saved - a.data.saved);
      state.recoveryCopies = copies;
      state.choice.replaceChildren(...recoveryOptions(copies));
      // Never redirect a retry to a different copy when another editor changed the list.
      if (selectedKey) {
        state.choice.value = selectedKey;
        message = selectedCopy(state) ? 'This copy changed in another tab.' : 'The selected copy is no longer available.';
        if (!selectedCopy(state) && copies.length) message += ' Choose another copy to continue.';
      }
      state.choice.closest('div').hidden = copies.length === 1 && state.choice.selectedIndex === 0;
      state.form.querySelector('[data-draft-recovery]').hidden = !copies.length;
      describeRecovery(state, message);
    } catch {
      recoveryMessage(state, 'Could not load recovery copies from this browser.', true);
    }
  }

  function initialBaseline(state) {
    const {form} = state;
    // Rejected ordinary submissions already contain unsaved edits.
    if (form.hasAttribute('data-unsaved')) return '';

    // The author may have used the native fields before the editor loaded.
    // Keep the initialized component values, but compare ordinary fields to their HTML defaults.
    const baseline = snapshot(state);
    // The image picker can run first. Hidden inputs mirror changes into defaultValue.
    baseline.previewImage = form.elements.previewImage.dataset.initialValue;
    for (const field of state.fields) {
      if (field.type === 'hidden' || state.componentSources.includes(field)) continue;
      if (field.type === 'radio') {
        if (field.defaultChecked) baseline[field.name] = field.value;
      } else if (field.type === 'select-one') {
        const selected = [...field.options].find(option => option.defaultSelected);
        baseline[field.name] = (selected || field.options[0])?.value ?? '';
      } else {
        baseline[field.name] = field.type === 'checkbox' ? field.defaultChecked : field.defaultValue;
      }
    }
    // A loaded revision is an edit relative to the current saved version.
    if (form.dataset.currentContent) {
      for (const [name, value] of Object.entries(JSON.parse(form.dataset.currentContent))) {
        // Match browser normalization without changing the editor.
        const field = form.elements.namedItem(name)?.cloneNode();
        if (field) field.value = value;
        baseline[name] = field?.value ?? value;
      }
    }
    return JSON.stringify(baseline);
  }

  function initialize() {
    document.querySelectorAll('form[data-draft-owner]').forEach(form => {
      if (states.has(form) || !form.dataset.draftOwner) return;
      const ownerPrefix = prefix + form.dataset.draftOwner + ':';
      // New subpages have different initial parents, but share the new-page editor.
      const scope = ownerPrefix + new URL(form.action).pathname + ':';
      const state = {
        form, ownerPrefix, scope, key: scope + crypto.randomUUID(), restored: null,
        panel: form.querySelector('.draft-recovery'),
        choice: form.querySelector('[data-draft-choice]'), recoveryCopies: [],
        fields: [...form.querySelectorAll('input[name], textarea[name], select[name]')].filter(field => field.type !== 'file' && field.name !== 'version' && !field.closest('[data-component-id]')),
        componentSources: [...form.querySelectorAll('[data-post-component] textarea[name], [data-post-picker-source]')].filter(field => !field.closest('[data-component-id]')),
        status: form.querySelector('[data-draft-status]')
      };
      state.baseline = initialBaseline(state);
      states.set(form, state);
      publishBaseline(state);
      state.status.hidden = false;
      state.choice.addEventListener('change', () => describeRecovery(state));
      offerRecovery(state);
      if (dirty(state)) persist(state);
      const changed = event => {
        if (event?.target === state.choice) return;
        state.approved = null;
        clearTimeout(state.timer);
        if (!state.status.classList.contains('draft-status--error')) {
          setStatus(state, dirty(state) ? 'Unsaved changes.' : 'No unsaved changes.');
        }
        state.timer = setTimeout(() => persist(state), 500);
      };
      form.addEventListener('input', changed);
      form.addEventListener('change', changed);
      form.addEventListener('blog:editor-adopt-fields', event => {
        if (state.baseline) {
          const baseline = JSON.parse(state.baseline);
          const current = snapshot(state);
          for (const name of event.detail) {
            if (Object.hasOwn(current, name)) baseline[name] = current[name];
          }
          state.baseline = JSON.stringify(baseline);
          publishBaseline(state);
        }
        changed();
        persist(state);
      });
      function restoreCopy(copy) {
        if (!active(state) || selectedCopy(state) !== copy) return;
        try {
          if (localStorage.getItem(copy.key) !== copy.raw) {
            offerRecovery(state, {selectedKey: copy.key});
            return;
          }
        } catch { /* A cached copy can still be restored if storage is unavailable. */ }
        const keepPublication = unavailablePublication(state, copy);
        for (const field of state.fields) {
          // Fields added after this copy was saved keep their current settings.
          if (!Object.hasOwn(copy.data.fields, field.name)) {
            if (field.name === 'seriesRemovalIndex') field.value = '';
            continue;
          }
          if (field.name === 'published' && keepPublication) continue;
          if (field.name === 'publishTimeZone' && !copy.data.fields.publishDate && !copy.data.fields.publishTime) continue;
          if (field.name === 'parentID') restoreParent(field, copy.data.fields.parentID);
          else if (field.type === 'checkbox') field.checked = copy.data.fields[field.name];
          else if (field.type === 'radio') field.checked = field.value === copy.data.fields[field.name];
          else field.value = copy.data.fields[field.name];
        }
        const editor = getMarkdownEditor(form.elements.content);
        editor?.setMarkdown(form.elements.content.value);
        editor?.placement?.resetHistory();
        restoreComponentInstances(form, copy.data.fields);
        state.componentSources.forEach(field => field.dispatchEvent(new Event('change', {bubbles: true})));
        form.elements.componentOrder?.dispatchEvent(new Event('change', {bubbles: true}));
        form.querySelectorAll('[data-image-value]').forEach(field => field.dispatchEvent(new Event('change', {bubbles: true})));
        state.restored = copy;
        form.dispatchEvent(new Event('input', {bubbles: true}));
        persist(state);
        state.recoveryCopies = [];
        state.choice.replaceChildren();
        state.form.querySelector('[data-draft-recovery]').hidden = true;
        state.panel.hidden = true;
        if (!state.status.classList.contains('draft-status--error')) {
          setStatus(state, 'Copy restored. Save to apply changes.');
        }
      }
      form.querySelector('[data-draft-restore]').addEventListener('click', () => {
        const copy = selectedCopy(state);
        if (!copy) return;
        if (dirty(state)) {
          window.blogConfirm({title: 'Replace your current edits?', message: 'Restoring this browser copy replaces the fields in this editor. Saved content stays unchanged until you save.', action: 'Restore copy', cancel: 'Keep editing'}, () => restoreCopy(copy));
        } else restoreCopy(copy);
      });
      form.querySelector('[data-draft-discard]').addEventListener('click', () => {
        const copy = selectedCopy(state);
        if (!copy) return;
        const label = state.choice.selectedOptions[0].text;
        const confirmation = {title: 'Discard this browser copy?', message: `Remove “${label}” from this browser?`, action: 'Discard copy', cancel: 'Keep copy'};
        window.blogConfirm(confirmation, () => {
          if (!active(state) || selectedCopy(state) !== copy) return;
          try {
            if (!removeCopy(copy)) return offerRecovery(state, {selectedKey: copy.key});
          } catch {
            describeRecovery(state, 'Browser copy could not be discarded. Try again.', true);
            return;
          }
          offerRecovery(state, {message: 'Browser copy discarded.'});
        });
      });
    });
  }

  function allowLeave(candidates, proceed, decline) {
    const changed = [...candidates].filter(state => active(state) && dirty(state) && state.approved !== encoded(state));
    changed.forEach(persist);
    if (!changed.length) return true;
    const snapshots = changed.map(state => encoded(state));
    window.blogConfirm({title: 'Leave without saving?', message: 'Your edits have not been saved to the server. Any available recovery copy will stay in this browser.', action: 'Leave without saving', cancel: 'Keep editing'}, () => {
      if (changed.some((state, index) => !active(state) || encoded(state) !== snapshots[index])) { decline?.(); return; }
      changed.forEach((state, index) => { state.approved = snapshots[index]; });
      proceed();
    }, decline);
    return false;
  }

  document.addEventListener('click', event => {
    const link = event.target.closest('a[href]');
    // Chooser pagination and filtering replace only the image results, not an editor.
    if (link?.matches('.media-browser [data-media-page]')) return;
    if (!link || link.hasAttribute('download') || link.target === '_blank' || event.ctrlKey || event.metaKey || event.shiftKey || link.getAttribute('href').startsWith('#')) return;
    // The album viewer opens over the editor and preserves its unsaved fields.
    if (window.htmx && link.matches('form [data-album-reader][hx-post]') && typeof HTMLDialogElement !== 'undefined' && event.button === 0 && !event.altKey) return;
    if (!allowLeave(states.values(), () => { if (link.isConnected) link.click(); })) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  }, true);
  document.addEventListener('submit', event => {
    if (event.target.method === 'dialog' || event.target.matches('.media-browser [data-media-filters], .download-library #file-library-search')) return;
    const state = states.get(event.target);
    if (state) {
      persist(state);
      state.approved = null;
    } else if (!allowLeave(states.values(), () => { if (event.target.isConnected) event.target.requestSubmit(event.submitter ?? undefined); })) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  }, true);
  // Only an uncanceled ordinary submission can leave before the server responds.
  // HTMX saves and upload-blocked submissions must retain the unsaved-edit warning.
  window.addEventListener('submit', event => {
    const state = states.get(event.target);
    if (state && !event.defaultPrevented) state.approved = encoded(state);
  });
  const departures = new WeakMap();
  document.addEventListener('htmx:config:request', event => {
    const {ctx} = event.detail;
    // Browser traversal has already changed the URL. Preserve recovery copies
    // during cleanup, without stopping the history restoration midway.
    if (ctx.request.headers['HX-History-Restore-Request'] === 'true') return;
    const candidates = [...states.values()].filter(state => ctx.target?.contains(state.form) && active(state) && dirty(state));
    if (candidates.length) {
      departures.set(ctx, candidates);
      ctx.confirm = true;
    }
  });
  document.addEventListener('htmx:confirm', event => {
    const {ctx, issueRequest, dropRequest} = event.detail;
    const candidates = departures.get(ctx);
    if (!candidates) return;
    event.preventDefault();
    if (allowLeave(candidates, issueRequest, dropRequest)) issueRequest();
  });
  window.addEventListener('beforeunload', event => {
    const changed = [...states.values()].filter(state => active(state) && dirty(state));
    changed.forEach(persist);
    if (changed.some(state => state.approved !== encoded(state))) {
      event.preventDefault();
      event.returnValue = '';
    }
  });
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) states.forEach(persist);
  });
  document.addEventListener('htmx:before:history:update', () => states.forEach(persist));
  document.addEventListener('htmx:before:cleanup', event => {
    const state = states.get(event.target);
    if (state) {
      persist(state);
      states.delete(state.form);
    }
  });
  const submissions = new WeakMap();
  document.addEventListener('htmx:before:request', event => {
    const {ctx} = event.detail;
    const state = states.get(ctx.sourceElement);
    if (state) {
      // Only the copy explicitly restored into this submission belongs to it.
      submissions.set(ctx, {baseline: encoded(state), restored: state.restored});
      persist(state);
    }
  });
  // HTMX 4 delivers HX-Trigger events after starting redirects. Read the commit
  // confirmation from the response first so a successful save can leave safely.
  document.addEventListener('htmx:before:response', event => {
    const {ctx} = event.detail;
    if (!ctx.response.raw.ok || ctx.response.headers.get('HX-Trigger') !== 'blog:content-saved') return;
    const state = states.get(ctx.sourceElement);
    const submitted = submissions.get(ctx);
    if (!state || !submitted) return;
    state.baseline = submitted.baseline;
    publishBaseline(state);
    persist(state);
    if (submitted.restored) {
      try {
        removeCopy(submitted.restored);
        state.restored = null;
      } catch { setStatus(state, 'The restored recovery copy could not be cleared.', true); }
    }
  });
  document.addEventListener('htmx:finally:request', () => states.forEach(state => { state.approved = null; }));
  initialize();
  document.addEventListener('htmx:after:process', initialize);
})();
