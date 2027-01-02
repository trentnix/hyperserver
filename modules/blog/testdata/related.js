(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const deadline = Date.now() + 12000;
    while (!predicate()) {
      if (Date.now() > deadline) throw new Error('Timed out: ' + predicate);
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  };
  const set = (input, value) => { input.value = value; input.dispatchEvent(new Event('input', {bubbles: true})); };
  async function checkPickerSwaps(search, status, source) {
    const before = source.value;
    const outside = document.createElement('div');
    outside.id = 'outside-picker';
    outside.textContent = 'Keep this';
    document.body.append(outside);
    const marker = '<template data-post-picker-metadata></template>';
    async function reply(html, target) {
      search.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        if (target) ctx.target = target;
        ctx.fetch = async () => new Response(html, {headers: {'Content-Type': 'text/html'}});
      }, {once: true});
      let finished = false;
      search.addEventListener('htmx:finally:request', () => { finished = true; }, {once: true});
      set(search, 'check response');
      search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}));
      await wait(() => finished);
      assert(outside.textContent === 'Keep this' && source.value === before, 'Picker response changed another target or the selection.');
    }
    await reply(marker + '<div hx-swap-oob="innerHTML:#outside-picker">Unexpected</div>');
    assert(status.querySelector('button'), 'An out-of-band task must reject the entire picker response.');
    await reply(marker, outside);
    assert(status.querySelector('button'), 'A picker must reject swaps aimed at a different target.');
    const title = document.title;
    await reply(marker + '<title>Unexpected</title>');
    assert(status.querySelector('button') && document.title === title, 'Picker results must not change the page title.');
    await reply('<template data-post-picker-metadata data-more="More matches"></template>' +
      '<button data-choice-id="sample" title="Sample"><small></small><svg><path/></svg></button>');
    assert(status.textContent === 'More matches' && status.getBoundingClientRect().bottom <= search.getBoundingClientRect().top,
      'The result limit must be visible above the open suggestions.');
    await reply('<template class="choices" aria-label="Choices" data-post-picker-metadata></template>');
    assert(status.textContent === 'No matching posts or pages.', 'Extra attributes before the metadata marker must be accepted.');
    outside.remove();
  }
  window.addEventListener('error', event => report('Browser error: ' + event.message));
  try {
    const stage = sessionStorage.getItem('related-stage');
    if (stage === 'view') {
      await wait(() => document.querySelector('.post-body .related-posts'));
      const navigation = document.querySelector('.post-body .related-posts');
      assert(navigation.querySelector('h3').textContent === 'Keep reading' && navigation.querySelectorAll('li').length === 2 && !navigation.textContent.includes('Private draft'), 'Readers must see the heading and public targets only.');
      assert(navigation.querySelector('li:first-child a').pathname === '/page/second-target-page' && navigation.querySelector('li:nth-child(2) a').pathname.startsWith('/post/s/'), 'Mixed links must use their current URLs and keep the chosen order.');
      const edit = document.querySelector('a[href^="/post/update/"]');
      await htmx.ajax('GET', edit.getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
      await wait(() => document.querySelector('[data-post-picker-selections]')?.children.length === 3 && !document.querySelector('[data-post-picker-results]').hasAttribute('aria-busy'));
      const restored = document.querySelector('[data-related-editor]');
      assert(restored.querySelector('[data-component-unsaved]').hidden, 'Reopened component must match its saved baseline.');
      assert(document.documentElement.scrollWidth <= innerWidth + 1, 'The saved editor must fit narrow viewports.');
      if (innerWidth === 320) {
        const form = restored.closest('form');
        componentRowIn(form, 'related-posts').querySelector('[data-component-edit]').click();
        const search = restored.querySelector('[data-post-picker-search]');
        let pending, release, finished, triggered;
        search.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
          pending = ctx;
          ctx.fetch = () => new Promise(resolve => { release = resolve; });
        }, {once: true});
        document.addEventListener('htmx:finally:request', ({detail: {ctx}}) => { if (ctx === pending) finished = true; });
        document.addEventListener('unexpected-picker-event', () => { triggered = true; });
        search.focus();
        set(search, 'search before leaving');
        await wait(() => release);
        await htmx.ajax('GET', location.pathname, {target: '#article-content', swap: 'innerHTML'});
        assert(!search.isConnected && pending.request.signal.aborted, 'Removing the editor must cancel its pending picker request.');
        release(new Response('', {headers: {'HX-Redirect': '/login', 'HX-Trigger': 'unexpected-picker-event'}}));
        await wait(() => finished);
        assert(!triggered && !pending.keepIndicators, 'A late response must not redirect or trigger events.');
      }
      sessionStorage.removeItem('related-stage');
      await report('PASS');
      return;
    }
    if (stage === 'recover') {
      await wait(() => document.querySelector('[data-draft-recovery]') && !document.querySelector('[data-draft-recovery]').hidden);
      document.querySelector('[data-draft-restore]').click();
      await wait(() => document.querySelector('[data-post-picker-selections]')?.children.length === 3 && !document.querySelector('[data-post-picker-results]').hasAttribute('aria-busy'));
      assert(document.querySelector('[data-post-picker-title]').value === 'Keep reading', 'Draft recovery must preserve the heading and selections.');
      sessionStorage.setItem('related-stage', 'view');
      document.querySelector('#post-form').requestSubmit();
      return;
    }
    await wait(() => document.querySelector('#post-form .CodeMirror') && document.querySelector('[name="related"]').hidden);
    const testDarkSearch = innerWidth === 1100;
    if (testDarkSearch) document.querySelector('[data-appearance-toggle]').click();
    const form = document.querySelector('#post-form');
    await addTestComponent(form.querySelector('[data-component-add="related-posts"]'));
    const section = form.querySelector('[data-related-editor]');
    const source = form.elements.related;
    const results = section.querySelector('[data-post-picker-results]');
    const rows = () => [...section.querySelector('[data-post-picker-selections]').children];
    const search = section.querySelector('[data-post-picker-search]');
    const status = section.querySelector('[data-post-picker-status]');
    const heading = section.querySelector('[data-post-picker-title]');
    const dialogBody = section.closest('.component-dialog-body');
    const checkSearchFeedback = feedback => {
      const viewport = dialogBody.getBoundingClientRect();
      const box = feedback.getBoundingClientRect();
      const field = search.getBoundingClientRect();
      assert(field.top >= viewport.top && box.top >= field.bottom && box.bottom <= viewport.bottom + 1,
        'The search field and feedback must fit above the dialog footer.');
      assert(feedback.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2)),
        'Search feedback must be visible and reachable by pointer.');
    };
    const labelRect = heading.labels[0].getBoundingClientRect();
    const headingRect = heading.getBoundingClientRect();
    assert(labelRect.bottom < headingRect.top && labelRect.left === headingRect.left && headingRect.width === search.getBoundingClientRect().width, 'The heading label must sit above an input aligned with the search field.');
    assert(results.hidden && results.children.length === 0 && search.getAttribute('aria-expanded') === 'false', 'Adding the component must not preload a list of post choices.');
    assert(section.querySelector('.post-picker-selected-panel').hidden, 'An empty component must not show an empty selected-post panel.');
    assert(!section.querySelector('[data-component-unsaved]').hidden, 'A new component must show unsaved changes.');
    form.noValidate = true;
    set(form.elements.title, 'Related browser review');
    set(form.elements.slug, 'related-browser-review');
    form.requestSubmit();
    await wait(() => source.getAttribute('aria-invalid') === 'true');
    assert(section.contains(document.activeElement), 'An empty selection must focus its component.');
    for (const title of ['A long target', 'Second target page', 'Private draft target']) {
      search.focus();
      set(search, title);
      await wait(() => !results.hidden && [...results.children].some(button => button.textContent.startsWith(title)));
      checkSearchFeedback(results.firstElementChild);
      assert(search.getAttribute('aria-expanded') === 'true', 'Search must announce its open suggestions.');
      const escape = () => search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}));
      assert(!escape() && results.hidden && search.getAttribute('aria-expanded') === 'false', 'Escape must dismiss suggestions before closing the dialog.');
      assert(escape(), 'Escape must reach the dialog when the search is closed.');
      set(search, title);
      await wait(() => !results.hidden && results.children.length > 0);
      search.dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', bubbles: true}));
      assert(search.getAttribute('aria-activedescendant') === results.firstElementChild.id, 'Arrow keys must identify the active suggestion.');
      if (testDarkSearch) {
        const active = getComputedStyle(results.firstElementChild);
        const surface = getComputedStyle(results).backgroundColor;
        assert(active.backgroundColor !== surface && testColorContrast(active.color, active.backgroundColor) >= 4.5,
          'Dark mode must keep the keyboard highlight distinct and readable.');
      }
      search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}));
      await wait(() => rows().some(row => row.textContent.includes(title)) && !results.hasAttribute('aria-busy'));
      assert(!results.hidden && search.value === title && search.getAttribute('aria-expanded') === 'true', 'Adding a post must preserve the query and keep suggestions open.');
      assert(results.firstElementChild.getAttribute('aria-selected') === 'true' && results.firstElementChild.querySelector('small').textContent.endsWith(' · Added'), 'Added posts must be marked in the results.');
      if (testDarkSearch) {
        const added = results.firstElementChild;
        assert(testColorContrast(getComputedStyle(added.querySelector('small')).color, getComputedStyle(added).backgroundColor) >= 4.5,
          'Dark mode must keep added search results readable.');
      }
    }
    assert(JSON.parse(source.value).links.length === 3 && source.getAttribute('aria-invalid') !== 'true', 'Selection must update source and clear its error.');
    assert(rows()[0].querySelector('small').textContent === 'Post' && rows()[1].querySelector('small').textContent === 'Page', 'Posts and pages must be easy to distinguish in the selection.');
    assert(rows()[2].querySelector('small').textContent === 'Post · Draft', 'Draft targets need a concise publication hint.');
    assert(section.querySelector('[data-post-picker-count]').textContent === '3' && !section.querySelector('.post-picker-selected-panel').hidden, 'The selected-post heading must show the current count.');
    for (const row of rows()) {
      const stacked = row.querySelector('.post-picker-selection-actions').getBoundingClientRect().top >= row.querySelector('.post-picker-selection-details').getBoundingClientRect().bottom;
      assert(row.getBoundingClientRect().height <= (stacked ? 112 : 76), 'Selected links must remain compact while giving narrow-screen titles their own line.');
      assert(row.querySelector('.post-picker-selection-actions').getBoundingClientRect().height === 44, 'Movement and removal controls must stay together on one line.');
      const title = row.querySelector('strong');
      assert(title.title === title.textContent && title.getBoundingClientRect().height <= parseFloat(getComputedStyle(title).lineHeight) * 2 + 1, 'Long titles must stop after two lines while retaining their full text.');
      assert(title.getBoundingClientRect().width >= 150, 'Titles need enough room to read beside movement and removal controls.');
    }
    assert(section.querySelector('.post-picker-search-panel').getBoundingClientRect().bottom <= section.querySelector('.post-picker-selected-panel').getBoundingClientRect().top, 'Search and selected posts must form one column at every width.');
    const original = JSON.parse(source.value).links;
    rows()[0].querySelectorAll('button')[1].click();
    assert(JSON.parse(source.value).links[1] === original[0] && document.activeElement.closest('[data-post-picker-id]').dataset.postPickerId === original[0], 'Movement must preserve focus and author order.');
    set(section.querySelector('[data-post-picker-title]'), 'Keep reading');
    search.focus();
    set(search, 'no such title');
    await wait(() => status.textContent === 'No matching posts or pages.');
    checkSearchFeedback(status);
    assert(rows().length === 3, 'Searching must preserve selected posts.');
    const savedSource = source.value;
    if (innerWidth === 320) {
      await checkPickerSwaps(search, status, source);
      const nativeFetch = window.fetch;
      let configuredTimeout, attempts = 0, abortReason;
      search.addEventListener('htmx:config:request', event => {
        const {request} = event.detail.ctx;
        configuredTimeout = request.timeout;
        request.timeout = 350;
      }, {once: true});
      window.fetch = (url, options) => new URL(url, location.href).searchParams.get('q') === 'timeout test' ? new Promise((_, reject) => {
        attempts++;
        options.signal.addEventListener('abort', () => {
          abortReason = options.signal.reason;
          reject(new DOMException('Aborted', 'AbortError'));
        }, {once: true});
      }) : nativeFetch(url, options);
      set(search, 'timeout test');
      search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}));
      await wait(() => status.querySelector('button'));
      window.fetch = nativeFetch;
      assert(configuredTimeout === 10000 && attempts === 1 && abortReason === 'timeout' && source.value === savedSource,
        'Enter must consume the debounced search, and the configured timeout must offer Retry without changing the selection.');
      status.querySelector('button').click();
      await wait(() => status.textContent === 'No matching posts or pages.');
    }
    await removeTestComponent(section.querySelector('[data-component-remove]'));
    assert(section.hidden && !source.value, 'Removal must clear component source.');
    await undoTestComponent(form.querySelector('[data-component-undo="related-posts"]'));
    await wait(() => rows().length === 3 && !results.hasAttribute('aria-busy'));
    assert(!section.hidden && source.value === savedSource, 'Undo must restore every selected ID and the heading.');
    const nativeFetch = window.fetch;
    window.fetch = (url, options) => String(url).startsWith('/post/related?') ? new Promise((resolve, reject) => {
      const params = new URL(url, location.href).searchParams;
      assert(options.headers['HX-Request'] === 'true' && [...params.keys()].every(key => ['q', 'ids', 'exclude'].includes(key)),
        'HTMX search must send only picker parameters, never the unsaved editor form.');
      const timer = setTimeout(() => nativeFetch(url, options).then(resolve, reject), 300);
      options.signal.addEventListener('abort', () => {
        clearTimeout(timer);
        reject(new DOMException('Aborted', 'AbortError'));
      }, {once: true});
    }) : nativeFetch(url, options);
    source.dispatchEvent(new Event('change', {bubbles: true}));
    assert(rows().every(row => row.querySelector('strong').textContent === 'Selected link'), 'The delayed lookup must leave metadata pending for this check.');
    set(search, 'Second target page');
    set(search, '');
    await wait(() => rows().every(row => row.querySelector('strong').textContent !== 'Selected link') && !results.hasAttribute('aria-busy'));
    assert(source.value === savedSource && results.hidden, 'Clearing an interrupted search must resolve selected titles without changing selections or showing suggestions.');
    window.fetch = nativeFetch;
    search.focus();
    set(search, 'Capacity');
    await wait(() => !results.hidden && results.children.length === 9 && !results.hasAttribute('aria-busy'));
    const choices = [...results.children];
    const positions = choices.map(choice => choice.offsetTop);
    let selectionRequests = 0;
    window.fetch = (url, options) => {
      if (String(url).startsWith('/post/related?')) selectionRequests++;
      return nativeFetch(url, options);
    };
    for (const choice of choices.slice(0, 3)) {
      choice.focus();
      choice.click();
      assert(!results.hidden && search.value === 'Capacity' && document.activeElement === search, 'Clicking results must keep the query, suggestions, and keyboard focus ready for another selection.');
      assert(choices.every((choice, index) => results.children[index] === choice && choice.offsetTop === positions[index]), 'Adding posts must preserve every result row and its position.');
      assert(choice.getAttribute('aria-selected') === 'true' && choice.getAttribute('aria-disabled') === 'true' && choice.querySelector('small').textContent.endsWith(' · Added'), 'An added result must show its selected state and prevent duplicate selection.');
    }
    choices[0].focus();
    choices[0].click();
    search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}));
    assert(rows().length === 6 && document.activeElement === search, 'Repeated clicks or Enter on added results must preserve search focus without duplicating a post.');
    search.dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', bubbles: true}));
    assert(search.getAttribute('aria-activedescendant') === choices[3].id, 'Keyboard navigation must skip results already added.');
    search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}));
    assert(rows().length === 7 && !results.hidden, 'Enter must add the next available result without closing the list.');
    results.scrollTop = results.scrollHeight;
    const scroll = results.scrollTop;
    choices[8].focus({preventScroll: true});
    choices[8].click();
    assert(results.scrollTop === scroll, 'Adding a visible result must preserve the result list scroll position.');
    assert(selectionRequests === 0, 'Adding results must not reload or reorder the search response.');
    window.fetch = nativeFetch;
    for (const choice of choices.slice(4, 8)) choice.click();
    const limit = section.querySelector('[data-post-picker-limit]');
    assert(rows().length === 12 && search.disabled && results.hidden && !limit.hidden && limit.textContent.includes('Remove one') && search.getAttribute('aria-describedby').includes(limit.id), 'The selection limit must close suggestions and explain the disabled search immediately.');
    section.querySelector('[data-post-picker-title]').dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}));
    section.querySelector('[data-post-picker-title]').focus();
    await wait(() => !results.hasAttribute('aria-busy'));
    assert(!limit.hidden && search.disabled, 'Dismissing suggestions or leaving search must preserve the selection-limit explanation.');
    window.fetch = (url, options) => String(url).startsWith('/post/related?') ? Promise.resolve(new Response('Unavailable', {status: 503})) : nativeFetch(url, options);
    source.dispatchEvent(new Event('change', {bubbles: true}));
    await wait(() => status.querySelector('button'));
    window.fetch = nativeFetch;
    status.querySelector('button').click();
    await wait(() => rows().every(row => row.querySelector('strong').textContent !== 'Selected link'));
    assert(rows().length === 12 && search.disabled && status.textContent === '', 'Retry must resolve all selected links when the search field is disabled.');
    rows()[0].querySelector('button:last-child').click();
    assert(!search.disabled && limit.hidden && !search.getAttribute('aria-describedby').includes(limit.id), 'Removing a selection must reenable search and remove the limit explanation from its accessible description.');
    source.value = savedSource;
    source.dispatchEvent(new Event('change', {bubbles: true}));
    await wait(() => !results.hasAttribute('aria-busy'));
    search.focus();
    window.fetch = (url, options) => String(url).startsWith('/post/related?') ? Promise.resolve(new Response('<h1>Sign in</h1>', {headers: {'Content-Type': 'text/html'}})) : nativeFetch(url, options);
    set(search, 'failure');
    await wait(() => status.textContent.includes('Unable to load posts and pages.'));
    assert(source.value === savedSource && rows().length === 3 && results.children.length === 0,
      'An unexpected HTML response must not replace choices or change unsaved selections.');
    checkSearchFeedback(status);
    search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Tab', bubbles: true, cancelable: true}));
    const retry = status.querySelector('button');
    assert(retry, 'Tab must leave Retry available as the next keyboard action.');
    retry.focus();
    assert(document.activeElement === retry, 'Retry must be focusable.');
    window.fetch = nativeFetch;
    retry.click();
    await wait(() => status.textContent === 'No matching posts or pages.');
    let finishDismissedSearch;
    window.fetch = (url, options) => String(url).startsWith('/post/related?') ? new Promise(resolve => {
      finishDismissedSearch = () => resolve(new Response('Unavailable', {status: 503}));
    }) : nativeFetch(url, options);
    set(search, 'dismiss this search');
    await wait(() => finishDismissedSearch);
    search.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}));
    finishDismissedSearch();
    await wait(() => !results.hasAttribute('aria-busy'));
    assert(status.textContent === '', 'A failed request must not reopen search feedback after Escape.');
    window.fetch = nativeFetch;
    source.value = '{"posts":[false]}';
    source.dispatchEvent(new Event('change', {bubbles: true}));
    const sourceError = section.querySelector('[data-post-picker-source-error]');
    assert(!source.hidden && !sourceError.hidden && section.querySelector('[data-post-picker-controls]').disabled, 'Invalid source must remain repairable without enhancement.');
    source.value = savedSource;
    source.dispatchEvent(new Event('change', {bubbles: true}));
    await wait(() => source.hidden && !results.hasAttribute('aria-busy'));
    assert(sourceError.hidden, 'Correcting the source must clear the error.');
    for (const button of section.querySelectorAll('.post-picker-selection-actions button')) {
      const box = button.getBoundingClientRect();
      assert(box.width >= 44 && box.height >= 44, 'Selected-post controls must provide touch targets.');
    }
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Long titles must fit the viewport.');
    const second = await addTestComponent(form.querySelector('[data-component-add="related-posts"]'));
    const secondSearch = second.querySelector('[data-post-picker-search]');
    const secondResults = second.querySelector('[data-post-picker-results]');
    secondSearch.focus();
    set(secondSearch, 'Capacity');
    await wait(() => !secondResults.hidden && secondResults.children.length === 9);
    secondResults.firstElementChild.click();
    assert(second !== section && results.hidden && source.value === savedSource && secondSearch.getAttribute('aria-controls') === secondResults.id,
      'A cloned picker must search and select independently without touching the original component.');
    second.closest('dialog').querySelector('[data-component-cancel]').click();
    form.querySelector('[name="published"][value="on"]').checked = true;
    form.dispatchEvent(new Event('input', {bubbles: true}));
    await wait(() => Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.v1:') && localStorage.getItem(key).includes('Keep reading')));
    sessionStorage.setItem('related-stage', 'recover');
    location.reload();
  } catch (error) {
    const search = document.querySelector('[data-post-picker-search]');
    const results = document.querySelector('[data-post-picker-results]');
    await report(error.message + '\n' + error.stack + '\n' + JSON.stringify({focus: document.activeElement?.id, query: search?.value, expanded: search?.getAttribute('aria-expanded'), hidden: results?.hidden, choices: results?.textContent, status: document.querySelector('[data-post-picker-status]')?.textContent}));
  }
})();
