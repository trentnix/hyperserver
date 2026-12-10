import {markField} from './forms.js';

const validID = id => typeof id === 'string' && /^[A-Z2-7]{26}$/.test(id);

export function pickerFeedback(section, text, signedOut) {
  return signedOut ? section.querySelector('[data-picker-sign-in]').content.cloneNode(true) : text;
}

export function createPostPicker(section, {
  source, maxPosts = 12, exclude = "", includePages = false, currentID = "",
  keepEmpty = false, onRemove = () => {}, parameters = () => ({}),
}) {
  const sourceLabel = section.querySelector('[data-post-picker-source-label]');
  const controls = section.querySelector('[data-post-picker-controls]');
  const title = section.querySelector('[data-post-picker-title]');
  const search = section.querySelector('[data-post-picker-search]');
  const selections = section.querySelector('[data-post-picker-selections]');
  const count = section.querySelector('[data-post-picker-count]');
  const selectedPanel = section.querySelector('.post-picker-selected-panel');
  const searchPanel = section.querySelector('.post-picker-search-panel');
  const results = section.querySelector('[data-post-picker-results]');
  const status = section.querySelector('[data-post-picker-status]');
  const limit = section.querySelector('[data-post-picker-limit]');
  const rowTemplate = section.querySelector('[data-post-picker-row]');
  const retryTemplate = section.querySelector('[data-post-picker-retry]');
  const item = includePages ? 'link' : 'post';
  const content = includePages ? 'posts and pages' : 'posts';
  const validLink = id => validID(id) || (includePages && typeof id === 'string' && id.startsWith('page:') && validID(id.slice(5)));
  const choiceLabel = (target, state) => [includePages && target?.kind, state].filter(Boolean).join(' · ');
  limit.textContent = `${maxPosts} ${item}s selected. Remove one to choose another.`;
  const lifetime = new AbortController();
  const targets = new Map();
  let selectedIDs = [], field = 'posts', request, pendingInput = false, resolved = false, suggesting = false, activeOption = -1;

  function hideSuggestions() {
    activeOption = -1;
    results.hidden = true;
    search.setAttribute('aria-expanded', 'false');
    search.removeAttribute('aria-activedescendant');
  }

  function closeSuggestions() {
    suggesting = false;
    hideSuggestions();
    if (searchPanel.contains(status) && !status.querySelector('[data-editor-feedback-sign-in]')) status.textContent = '';
  }

  function highlight(index) {
    const options = [...results.children];
    activeOption = index;
    options.forEach((option, i) => { option.dataset.active = String(i === index); });
    search.setAttribute('aria-activedescendant', options[index].id);
    options[index].scrollIntoView({block: 'nearest'});
  }

  // The dialog footer sits outside its scrollable body. Make space for the
  // results or message while keeping the focused search field in view.
  function revealSearchFeedback(feedback) {
    const body = section.closest('.component-dialog-body');
    if (!body || document.activeElement !== search) return;
    const viewport = body.getBoundingClientRect();
    const overflow = feedback.getBoundingClientRect().bottom + 8 - viewport.bottom;
    const room = search.getBoundingClientRect().top - viewport.top - 8;
    if (overflow > 0 && room > 0) body.scrollTop += Math.min(overflow, room);
  }

  function serialize() {
    const key = includePages && selectedIDs.some(id => id.startsWith('page:')) ? 'links' : field;
    source.value = keepEmpty || selectedIDs.length || title.value ? JSON.stringify({title: title.value, [key]: selectedIDs}) : '';
    markField(source, false);
    source.dispatchEvent(new Event('input', {bubbles: true}));
  }

  function updateChoice(button, post) {
    const added = selectedIDs.includes(post.id);
    const description = choiceLabel(post, post.state);
    button.setAttribute('aria-selected', String(added));
    button.setAttribute('aria-disabled', String(added));
    button.setAttribute('aria-label', `${added ? 'Added' : 'Add'} ${post.title}${description ? ` (${description})` : ''}`);
    button.querySelector('small').textContent = choiceLabel(post, added ? 'Added' : post.state);
    button.querySelector('path').setAttribute('d', added ? 'm5 12 4 4L19 6' : 'M12 5v14M5 12h14');
  }

  function renderSelections() {
    const focusedRow = selections.contains(document.activeElement) ? document.activeElement.closest('[data-post-picker-id]') : null;
    const focusedID = focusedRow?.dataset.postPickerId;
    const focusedControl = focusedRow ? [...focusedRow.querySelectorAll('button')].indexOf(document.activeElement) : -1;
    selections.replaceChildren();
    count.textContent = selectedIDs.length;
    selectedPanel.hidden = selectedIDs.length === 0;
    selectedIDs.forEach((id, index) => {
      const target = targets.get(id);
      const row = rowTemplate.content.firstElementChild.cloneNode(true);
      row.dataset.postPickerId = id;
      const name = row.querySelector('strong');
      name.textContent = target?.title || (resolved ? `${includePages ? 'Link' : 'Post'} unavailable` : `Selected ${item}`);
      name.title = name.textContent;
      const stateLabel = target?.state || (!target && resolved ? 'Unavailable' : '');
      const state = row.querySelector('small');
      state.textContent = [id === currentID && 'This post', choiceLabel(target, stateLabel)].filter(Boolean).join(' · ');
      state.hidden = !state.textContent;
      if (stateLabel) {
        state.title = 'Hidden from readers';
        state.dataset.state = stateLabel.toLowerCase();
      }
      for (const button of row.querySelectorAll('button')) {
        const direction = button.dataset.move;
        const label = target?.title || item;
        button.title = direction ? `Move ${label} ${direction}` : `Remove ${label}`;
        button.setAttribute('aria-label', button.title);
        button.disabled = direction === 'up' && index === 0 || direction === 'down' && index === selectedIDs.length - 1;
      }
      selections.append(row);
    });
    search.disabled = selectedIDs.length >= maxPosts;
    limit.hidden = !search.disabled;
    search.setAttribute('aria-describedby', `${source.id}-help ${status.id}` + (search.disabled ? ` ${limit.id}` : ''));
    if (search.disabled) closeSuggestions();
    if (focusedID) {
      const row = [...selections.children].find(row => row.dataset.postPickerId === focusedID);
      const control = row?.querySelectorAll('button')[focusedControl];
      if (control && !control.disabled) control.focus({preventScroll: true});
    }
  }

  function discardRequest() {
    request?.request.abort();
    request = undefined;
    results.removeAttribute('aria-busy');
  }

  const loadChoices = () => window.htmx?.trigger(search, 'post-picker:load');
  const choice = node => ({id: node.dataset.choiceId, title: node.title, kind: node.dataset.choiceKind, state: node.dataset.choiceState});
  function updateSelection() {
    serialize();
    renderSelections();
    for (const option of results.children) updateChoice(option, choice(option));
  }
  function remove(id) {
    const index = selectedIDs.indexOf(id);
    if (index < 0) return;
    selectedIDs.splice(index, 1);
    onRemove(id, index);
    updateSelection();
  }
  function insert(id, index) {
    if (!validLink(id) || selectedIDs.length >= maxPosts || selectedIDs.includes(id)) return;
    selectedIDs.splice(index < 0 ? selectedIDs.length : index, 0, id);
    updateSelection();
  }
  selections.addEventListener('click', event => {
    const button = event.target.closest('button:not(:disabled)');
    if (!button) return;
    const id = button.closest('li').dataset.postPickerId;
    const index = selectedIDs.indexOf(id);
    const direction = button.dataset.move;
    if (!direction) {
      remove(id);
      if (!controls.disabled) (selections.children[Math.min(index, selectedIDs.length - 1)]?.querySelector('button:last-child') || search).focus();
      return;
    }
    const next = index + (direction === 'up' ? -1 : 1);
    [selectedIDs[index], selectedIDs[next]] = [selectedIDs[next], selectedIDs[index]];
    serialize();
    renderSelections();
    const row = selections.children[next];
    (row.querySelector(`[data-move="${direction}"]:not(:disabled)`) || row.querySelector('button:not(:disabled)')).focus();
  });
  results.addEventListener('click', event => {
    const button = event.target.closest('[data-choice-id]');
    if (!button || results.hidden || search.disabled) return;
    const post = choice(button);
    if (selectedIDs.includes(post.id)) { search.focus({preventScroll: true}); return; }
    selectedIDs.push(post.id);
    serialize();
    renderSelections();
    updateChoice(button, post);
    if (search.disabled) selections.lastElementChild.querySelector('button:last-child').focus();
    else {
      search.focus({preventScroll: true});
      highlight([...results.children].indexOf(button));
    }
  });

  // The search lives inside the editor form. Send only picker values.
  search.addEventListener('htmx:config:request', event => {
    const {ctx} = event.detail;
    // Enter or a reload can satisfy an input event before its delay expires.
    if (ctx.sourceEvent.type === 'input' && !pendingInput) { event.preventDefault(); return; }
    pendingInput = false;
    const q = suggesting && !search.disabled ? search.value.trim() : '';
    if (section.hidden || controls.hidden || controls.disabled || !q && (resolved || !selectedIDs.length)) { event.preventDefault(); return; }
    ctx.request.body = new URLSearchParams({q, ids: selectedIDs.join(','), exclude, ...parameters()});
  });
  search.addEventListener('htmx:before:request', event => {
    request = event.detail.ctx;
    results.replaceChildren();
    hideSuggestions();
    status.textContent = suggesting ? `Finding ${content}…` : '';
    results.setAttribute('aria-busy', 'true');
    if (suggesting) revealSearchFeedback(status);
  });
  search.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    // A login page, error page, or obsolete result must not replace the list.
    if (ctx !== request || section.hidden || ctx.response.status !== 200 || !ctx.text.trimStart().startsWith('<template data-post-picker-metadata>') ||
        ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget) event.preventDefault();
  });
  search.addEventListener('htmx:error', event => event.stopPropagation());
  search.addEventListener('htmx:finally:request', event => {
    if (event.detail.ctx !== request) return;
    const signedOut = request.response?.status === 401;
    const hadQuery = new URL(request.request.action, location.href).searchParams.get('q');
    request = undefined;
    results.removeAttribute('aria-busy');
    status.textContent = '';
    if (section.hidden) return;
    const metadata = results.querySelector('[data-post-picker-metadata]');
    if (!metadata) {
      if (hadQuery && !suggesting && !signedOut) return;
      const retry = retryTemplate.content.firstElementChild.cloneNode(true);
      retry.addEventListener('click', () => {
        (search.disabled ? title : search).focus();
        if (!request) loadChoices();
      });
      status.append(pickerFeedback(section, `Unable to load ${content}.`, signedOut), ' ', retry);
      revealSearchFeedback(status);
      return;
    }
    targets.clear();
    for (const node of [...metadata.content.children, ...results.querySelectorAll('[data-choice-id]')]) {
      const post = choice(node);
      targets.set(post.id, post);
      if (node.matches('button')) {
        node.id = source.id + '-option-' + post.id;
        updateChoice(node, post);
      }
    }
    metadata.remove();
    resolved = true;
    renderSelections();
    const open = suggesting && !search.disabled && results.children.length > 0 && document.activeElement === search;
    results.hidden = !open;
    search.setAttribute('aria-expanded', String(open));
    if (suggesting && !results.children.length) status.textContent = `No matching ${includePages ? 'posts or pages' : 'posts'}.`;
    if (open || status.textContent) revealSearchFeedback(open ? results : status);
  });

  function read(load = true, members) {
    discardRequest();
    pendingInput = false;
    let value, ids, selectionField;
    try {
      value = source.value.trim() ? JSON.parse(source.value) : {posts: []};
      selectionField = includePages && value?.links != null ? 'links' : 'posts';
      ids = value?.[selectionField];
      const valid = selectionField === 'links' ? validLink : validID;
      if (!Array.isArray(ids) || !ids.every(valid) || ids.length > maxPosts || new Set(ids).size !== ids.length ||
          Object.keys(value).some(key => key !== selectionField && (key !== 'title' || typeof value.title !== 'string'))) throw new Error();
    } catch {
      source.hidden = sourceLabel.hidden = false;
      controls.hidden = controls.disabled = true;
      controls.after(status);
      status.textContent = `The ${item} selection source is invalid. Correct it before saving.`;
      return;
    }
    selectedIDs = ids;
    field = selectionField;
    resolved = Boolean(members);
    targets.clear();
    for (const node of members || []) targets.set(node.dataset.choiceId, choice(node));
    title.value = value.title || '';
    source.hidden = sourceLabel.hidden = true;
    controls.hidden = false;
    controls.disabled = section.hidden;
    searchPanel.append(status);
    results.replaceChildren();
    closeSuggestions();
    status.textContent = '';
    renderSelections();
    if (load) loadChoices();
  }

  title.addEventListener('input', serialize);
  search.addEventListener('input', () => {
    discardRequest();
    closeSuggestions();
    status.textContent = '';
    results.replaceChildren();
    pendingInput = true;
    suggesting = Boolean(search.value.trim());
  });
  search.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      if (suggesting || !results.hidden || status.textContent) {
        event.preventDefault();
        closeSuggestions();
      }
      return;
    }
    if (event.key === 'Tab') {
      if (event.shiftKey || !status.querySelector('a, button')) closeSuggestions();
      return;
    }
    if (['ArrowDown', 'ArrowUp'].includes(event.key) && !results.hidden && results.children.length) {
      event.preventDefault();
      const options = [...results.children];
      const step = event.key === 'ArrowDown' ? 1 : -1;
      let index = activeOption < 0 && step < 0 ? 0 : activeOption;
      for (let visited = 0; visited < options.length; visited++) {
        index = (index + step + options.length) % options.length;
        if (options[index].getAttribute('aria-disabled') !== 'true') { highlight(index); break; }
      }
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      if (!results.hidden) (results.children[activeOption] || results.querySelector('[aria-disabled="false"]'))?.click();
      else if (search.value.trim()) { suggesting = true; loadChoices(); }
    }
  });
  search.addEventListener('focus', () => {
    if (search.value.trim()) {
      suggesting = true;
      if (results.hidden || !results.children.length) loadChoices();
    }
  });
  searchPanel.addEventListener('focusout', event => {
    if (!searchPanel.contains(event.relatedTarget)) closeSuggestions();
  });
  document.addEventListener('pointerdown', event => {
    if (!searchPanel.contains(event.target)) closeSuggestions();
  }, {signal: lifetime.signal});
  source.addEventListener('change', () => read());
  search.addEventListener('htmx:before:cleanup', () => {
    discardRequest();
    lifetime.abort();
  }, {once: true});
  return {
    read,
    load: () => { if (!request) loadChoices(); },
    remove,
    insert,
    snapshot: () => source.value,
    clear: () => { source.value = ''; search.value = ''; read(false); },
    restore: copy => { source.value = copy; read(); },
    focus: () => { (source.hidden ? search.disabled || !window.htmx ? title : search : source).focus(); if (!request) loadChoices(); }
  };
}
