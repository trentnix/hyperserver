import {createPostPicker, pickerFeedback} from './post-picker.js';
import {jsonComponentValue, registerSourceComparison} from './post-components.js';

const initialized = new WeakSet();
function initialize(root) {
  for (const section of root.querySelectorAll('[data-series-panel]')) {
    if (initialized.has(section)) continue;
    initialized.add(section);
    const source = section.querySelector('[name="series"]');
    if (!source) continue;
    const form = source.form;
    registerSourceComparison(source, jsonComponentValue);
    const details = section.querySelector('details');
    const postID = section.dataset.postId;
    const id = form.elements.seriesID;
    const version = form.elements.seriesVersion;
    const original = form.elements.seriesBaseline;
    const removalIndex = form.elements.seriesRemovalIndex;
    const heading = section.querySelector('[data-series-selection-heading]');
    const contentHelp = section.querySelector('#series-content-help');
    const selection = section.querySelector('[data-series-selection]');
    const status = section.querySelector('[data-series-status]');
    const leave = section.querySelector('[data-series-leave]');
    const leavePending = section.querySelector('[data-series-leave-pending]');
    const undoLeave = section.querySelector('[data-series-undo-leave]');
    const actions = section.querySelector('[data-series-actions]');
    const searchPanel = section.querySelector('[data-series-search-panel]');
    const search = section.querySelector('[data-series-search]');
    const results = section.querySelector('[data-series-search-results]');
    const searchStatus = section.querySelector('[data-series-search-status]');
    const retry = section.querySelector('[data-series-search-retry]');
    const loader = section.querySelector('[data-series-load]');
    const loaded = section.querySelector('[data-series-load-result]');
    const lifetime = new AbortController();
    let savedID = section.dataset.savedSeries;
    let request, searchRequest, baseline, searching = false, focusMatch = false;
    const picker = createPostPicker(section, {
      source, maxPosts: postID ? 100 : 99, currentID: postID, keepEmpty: true,
      onRemove: (removed, index) => { if (removed === postID && id.value === savedID) removalIndex.value = index; },
      parameters: () => ({choices: '1', collection: id.value === 'new' ? '' : id.value}),
    });
    const snapshot = () => [id.value, version.value, jsonComponentValue(source.value)];
    const savedPosts = () => baseline?.[0] === id.value ? JSON.parse(baseline[2])?.posts : null;
    function setStatus(message = '', failed = false, signedOut = false) {
      const recoveryStatus = form.querySelector('[data-series-reload-status]');
      for (const element of [status, recoveryStatus]) {
        if (!element) continue;
        element.replaceChildren(pickerFeedback(section, message, signedOut));
        element.hidden = !(message || signedOut);
      }
      status.className = failed ? 'field-error' : 'form-hint';
      status.setAttribute('role', failed ? 'alert' : 'status');
    }
    function update() {
      source.disabled = !id.value;
      const controls = section.querySelector('[data-post-picker-controls]');
      section.setAttribute('aria-busy', String(Boolean(request)));
      if (actions) {
        actions.hidden = Boolean(id.value) || Boolean(savedID) || searching;
        searchPanel.hidden = Boolean(id.value) || !searching;
        section.querySelector('[data-series-cancel]').hidden = !id.value || Boolean(savedID);
        section.querySelector('[data-series-recovery]').hidden = Boolean(id.value) || !savedID;
        results.querySelectorAll('button').forEach(button => { button.disabled = Boolean(request); });
      }
      form.querySelectorAll('[data-series-reload-summary]').forEach(button => { button.disabled = Boolean(request); });
      let title = '', posts;
      try {
        const value = JSON.parse(source.value);
        title = value.title || '';
        if (Array.isArray(value.posts)) posts = value.posts;
      } catch { /* Invalid source stays available for correction. */ }
      const editingMembership = postID && savedID && id.value === savedID && source.hidden && posts;
      const leaving = Boolean(editingMembership && !posts.includes(postID));
      const focusUndo = leaving && (document.activeElement === leave || selection.contains(document.activeElement));
      if (!leaving) removalIndex.value = '';
      heading.hidden = !id.value;
      contentHelp.hidden = leaving;
      selection.hidden = !id.value || leaving;
      // Retain the source textarea in the submission. Only disable the hidden picker controls.
      controls.disabled = selection.hidden || controls.hidden;
      leave.hidden = !editingMembership || leaving;
      leave.disabled = Boolean(request);
      undoLeave.hidden = !leaving;
      undoLeave.disabled = Boolean(request);
      leavePending.hidden = !leaving;
      section.querySelector('[data-series-leave-empty]').hidden = !leaving || savedPosts()?.length !== 1;
      section.querySelector('[data-series-empty]').hidden = !postID || id.value === 'new' || !id.value || posts?.length !== 0;
      const label = section.querySelector('[data-series-title]');
      label.textContent = leaving ? 'Removal pending' : id.value === 'new' ? 'New series' : title;
      label.hidden = !id.value;
      section.querySelector('[data-series-unsaved]').hidden = baseline === undefined || baseline !== null && JSON.stringify(snapshot()) === JSON.stringify(baseline);
      if (focusUndo) undoLeave.focus({preventScroll: true});
    }
    function cancelRequests() {
      request?.abort();
      request = undefined;
      searchRequest?.request.abort();
      searchRequest = undefined;
      results.removeAttribute('aria-busy');
    }
    function clearMatches() {
      results.replaceChildren();
      results.hidden = true;
      retry.hidden = true;
      searchStatus.textContent = '';
      focusMatch = false;
    }
    function clearSearch() {
      search.value = '';
      clearMatches();
    }
    function read(members) {
      cancelRequests();
      searching = false;
      clearSearch();
      setStatus();
      picker.read(false, members);
      update();
      if (!members && details.open && !selection.hidden) picker.load();
    }
    function stage(value, revision, content, members) {
      id.value = value;
      version.value = revision;
      source.value = content;
      read(members);
      source.dispatchEvent(new Event('input', {bubbles: true}));
    }
    function cancelChoice() {
      cancelRequests();
      searching = false;
      clearSearch();
      setStatus();
      update();
      section.querySelector('[data-series-find]').focus();
    }
    source.addEventListener('change', () => { cancelRequests(); searching = false; clearSearch(); update(); });
    // The editor can initialize before HTMX processes its controls on a fresh
    // page. Load saved member titles on demand when the series is opened.
    details.addEventListener('toggle', () => { if (details.open && !selection.hidden) picker.load(); });
    section.addEventListener('invalid', () => { details.open = true; }, true);
    form.addEventListener('blog:editor-baseline', event => {
      const fields = event.detail;
      baseline = fields ? [fields.seriesID || '', fields.seriesVersion || '0', jsonComponentValue(fields.series || '')] : null;
      update();
    });
    form.addEventListener('input', update);
    form.addEventListener('change', update);
    source.addEventListener('blog:field-validation', () => {
      if (source.getAttribute('aria-invalid') === 'true') {
        details.open = true;
        queueMicrotask(() => {
          const recovery = form.querySelector('[data-series-reload-summary]');
          if (recovery) { recovery.focus(); return; }
          if (!leavePending.hidden) { undoLeave.focus(); return; }
          const title = section.querySelector('[data-post-picker-title]');
          if (source.hidden && !title.value.trim()) title.focus();
          else picker.focus();
        });
      }
    });
    section.querySelector('[data-series-create]')?.addEventListener('click', () => {
      stage('new', '0', JSON.stringify({title: '', posts: postID ? [postID] : []}));
      section.querySelector('[data-post-picker-title]').focus();
    });
    section.querySelector('[data-series-find]')?.addEventListener('click', () => {
      searching = true;
      update();
      search.focus();
    });
    section.querySelector('[data-series-cancel]')?.addEventListener('click', () => {
      stage('', '0', '');
      section.querySelector('[data-series-create]').focus();
    });
    section.querySelector('[data-series-search-cancel]')?.addEventListener('click', cancelChoice);
    leave.addEventListener('click', () => {
      picker.remove(postID);
      if (!leavePending.hidden) undoLeave.focus({preventScroll: true});
    });
    undoLeave.addEventListener('click', () => {
      const index = removalIndex.value ? Number(removalIndex.value) : NaN;
      picker.insert(postID, Number.isInteger(index) && index >= 0 ? index : savedPosts()?.indexOf(postID) ?? -1);
      picker.load();
      leave.focus({preventScroll: true});
    });
    form.addEventListener('click', event => {
      if (event.target.closest('[data-series-reload-summary]')) chooseSeries(postID ? '' : id.value, true);
    });

    function chooseSeries(value, reloading = false) {
      if (request) return;
      if (window.htmx) htmx.trigger(loader, 'series:load', {value, reloading});
      else if (reloading) reloadWithoutHTMX(value);
    }

    const seriesParameters = value => new URLSearchParams(value ? {collection: value} : {});
    const isSelectionFragment = (type, html) => type?.startsWith('text/html') && html.trimStart().startsWith('<template data-series-selection-response ');

    function startLoad(active, reloading) {
      request = active;
      setStatus(reloading ? 'Loading current series…' : '');
      if (!reloading) searchStatus.textContent = 'Loading series…';
      update();
    }

    function finishLoad(active, reloading, response, signedOut) {
      if (active !== request || !section.isConnected) return;
      request = undefined;
      const content = response?.content.querySelector('textarea');
      if (!content) {
        searchStatus.textContent = `${results.children.length} series shown.`;
        setStatus(reloading ? 'Unable to load the current series. Your edits are unchanged. Try again.' : 'Unable to load the series. Choose it again to retry.', true, signedOut);
        update();
        return;
      }
      if (reloading && postID) {
        savedID = response.dataset.id;
        original.value = response.dataset.baseline;
      }
      stage(response.dataset.id, response.dataset.version, content.value, response.content.querySelectorAll('[data-choice-id]'));
      if (!reloading) {
        section.querySelector('[data-post-picker-title]').focus();
        return;
      }
      if (postID) {
        baseline = snapshot();
        form.dispatchEvent(new CustomEvent('blog:editor-adopt-fields', {detail: ['seriesID', 'seriesVersion', 'seriesBaseline', 'seriesRemovalIndex', 'series']}));
      }
      update();
      setStatus('Current series loaded. Your post edits are unchanged.');
      details.open = true;
      details.querySelector('summary').focus({preventScroll: true});
      section.scrollIntoView({block: 'start'});
    }

    // Ordinary saves can still reach the conflict screen if HTMX did not load.
    async function reloadWithoutHTMX(value) {
      const active = new AbortController();
      startLoad(active, true);
      const url = new URL(loader.getAttribute('hx-get'), location.href);
      url.search = seriesParameters(value).toString();
      const timeout = setTimeout(() => active.abort(), 10000);
      let fragment, signedOut;
      try {
        const response = await fetch(url, {headers: {Accept: 'text/html'}, signal: active.signal, redirect: 'error'});
        signedOut = response.status === 401;
        if (response.status === 200) {
          const html = await response.text();
          if (!active.signal.aborted && isSelectionFragment(response.headers.get('Content-Type'), html)) {
            const template = document.createElement('template');
            template.innerHTML = html;
            fragment = template.content.firstElementChild;
          }
        }
      } catch { /* Show the same retry message as an unsuccessful HTMX request. */ }
      finally { clearTimeout(timeout); }
      finishLoad(active, true, fragment, signedOut);
    }

    loader.addEventListener('htmx:config:request', ({detail: {ctx}}) => {
      ctx.request.body = seriesParameters(ctx.sourceEvent.detail.value);
    });
    loader.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
      loaded.replaceChildren();
      startLoad(ctx.request, ctx.sourceEvent.detail.reloading);
    });
    loader.addEventListener('htmx:after:request', event => {
      const {ctx} = event.detail;
      if (ctx.request !== request || ctx.request.signal.aborted || ctx.response.status !== 200 ||
          !isSelectionFragment(ctx.response.headers.get('Content-Type'), ctx.text) ||
          ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget) event.preventDefault();
    });
    loader.addEventListener('htmx:error', event => event.stopPropagation());
    loader.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
      if (ctx.request !== request) return;
      const fragment = loaded.querySelector('template[data-series-selection-response]');
      fragment?.remove();
      finishLoad(ctx.request, ctx.sourceEvent.detail.reloading, fragment, ctx.response?.status === 401);
    });
    search.addEventListener('htmx:config:request', event => {
      const query = search.value.trim();
      if (searchPanel.hidden || request || !query) { event.preventDefault(); return; }
      event.detail.ctx.request.body = new URLSearchParams({q: query});
    });
    search.addEventListener('htmx:before:request', event => {
      searchRequest = event.detail.ctx;
      retry.hidden = true;
      results.setAttribute('aria-busy', 'true');
      searchStatus.textContent = 'Finding series…';
    });
    search.addEventListener('htmx:after:request', event => {
      const {ctx} = event.detail;
      if (ctx !== searchRequest || searchPanel.hidden || ctx.response.status !== 200 ||
          !ctx.text.trimStart().startsWith('<template data-series-search-response>') ||
          ctx.hx.redirect || ctx.hx.location || ctx.hx.refresh || ctx.hx.retarget) event.preventDefault();
    });
    search.addEventListener('htmx:error', event => event.stopPropagation());
    search.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
      if (ctx !== searchRequest) return;
      searchRequest = undefined;
      results.removeAttribute('aria-busy');
      const marker = results.querySelector('template[data-series-search-response]');
      retry.hidden = Boolean(marker);
      marker?.remove();
      const count = results.children.length;
      results.hidden = count === 0;
      const message = !marker ? 'Unable to search series. Try again.' : count ? `${count} series shown.` : 'No matching series.';
      searchStatus.replaceChildren(pickerFeedback(section, message, ctx.response?.status === 401));
      if (focusMatch && document.activeElement === search) results.querySelector('button')?.focus();
      focusMatch = false;
    });
    retry.addEventListener('click', () => {
      search.focus();
      window.htmx?.trigger(search, 'series-search:retry');
    });
    results.addEventListener('click', event => {
      const button = event.target.closest('[data-series-choice]:not(:disabled)');
      if (button) chooseSeries(button.dataset.seriesChoice);
    });
    search.addEventListener('input', () => {
      cancelRequests();
      clearMatches();
      setStatus();
      update();
    });
    search.addEventListener('keydown', event => {
      const first = results.querySelector('button:not(:disabled)');
      if (event.key !== 'Enter' && (event.key !== 'ArrowDown' || !first)) return;
      event.preventDefault();
      if (first) first.focus();
      else {
        focusMatch = true;
        if (!retry.hidden) retry.click();
      }
    });
    searchPanel?.addEventListener('keydown', event => {
      if (event.key === 'Escape') { event.preventDefault(); cancelChoice(); }
    });
    function blockPendingSave(event) {
      if (!request) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      details.open = true;
      setStatus('Wait for the series to load before saving.');
    }
    // Capture ordinary submissions before HTMX starts a request. Programmatic
    // HTMX submissions also pass through the request configuration event.
    form.addEventListener('submit', blockPendingSave, true);
    document.addEventListener('htmx:config:request', event => {
      if (event.detail.ctx.sourceElement === form) blockPendingSave(event);
    }, {signal: lifetime.signal});
    document.addEventListener('htmx:before:cleanup', event => {
      if (event.target.contains?.(section)) { cancelRequests(); lifetime.abort(); }
    }, {signal: lifetime.signal});
    read();
  }
}
document.addEventListener('htmx:after:process', event => initialize(event.target.parentElement || event.target));
initialize(document);
