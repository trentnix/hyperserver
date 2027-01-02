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
  const panel = () => document.querySelector('[data-series-panel]');
  const postForm = () => document.querySelector('#post-form');

  async function checkCappedResults(search, results) {
    set(search, 'Ferry');
    await wait(() => !results.hidden && results.children.length === 30);
    search.scrollIntoView({block: 'center'});
    const first = results.firstElementChild;
    const box = first.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
    assert(panel().querySelector('[data-post-picker-status]').textContent && first.title === 'Ferry' && first.contains(hit),
      'The search limit message must leave the first result clickable.');
    const duplicates = [...results.querySelectorAll('[data-choice-slug]')];
    assert(duplicates.length === 2 && duplicates[0].title === duplicates[1].title &&
      duplicates[0].dataset.choiceSlug !== duplicates[1].dataset.choiceSlug, 'Duplicate titles must have distinct slugs.');
    function checkSlug(row, label, expected) {
      const slug = row.querySelector('bdi');
      assert(slug.textContent === expected && slug.clientHeight > 0 &&
        slug.scrollHeight <= slug.clientHeight + 1 && slug.scrollWidth <= slug.clientWidth + 1 &&
        label.getAttribute('aria-label').includes(expected), 'Long duplicate titles must keep the full slug visible and accessible.');
    }
    for (const option of duplicates) checkSlug(option, option, option.dataset.choiceSlug);
    duplicates[0].click();
    const selected = panel().querySelector('[data-post-picker-selections]').lastElementChild;
    const remove = selected.querySelector('button:last-child');
    checkSlug(selected, remove, duplicates[0].dataset.choiceSlug);
    remove.click();
    search.focus();
  }

  try {
    if (sessionStorage.getItem('series-stage') === 'joined') {
      await wait(() => document.querySelector('.series-navigation') && document.querySelector('.post-heading h1')?.textContent === 'New series member');
      assert(document.querySelector('.series-navigation').textContent.includes('Part 4 of 4'), 'A new post must join the selected series with its first save.');
      sessionStorage.setItem('series-stage', 'member-edit');
      location.href = '/post/update/SOURCE_ID?returnTo=%2Fpost%2Fs%2Fseries-starting-point';
      return;
    }
    if (sessionStorage.getItem('series-stage') === 'member-edit') {
      await wait(() => panel()?.querySelector('[data-post-picker-source]').hidden);
      const editor = panel();
      const form = postForm();
      const source = form.elements.series;
      const rows = () => [...editor.querySelectorAll('[data-post-picker-id]')];
      assert(rows().length === 5 && rows().every(row => row.querySelector('strong').textContent === 'Selected post'),
        'The closed Series panel must not preload member titles.');
      panel().querySelector('details').open = true;
      await wait(() => rows().every(row => row.querySelector('strong').textContent !== 'Selected post'));
      const current = rows().find(row => row.dataset.postPickerId === 'SOURCE_ID');
      assert(current.querySelector('strong').textContent === 'Unsaved post title' && current.querySelector('small').textContent === 'This post' &&
        rows().some(row => row.querySelector('strong').textContent === 'New series member'),
        'Opening a directly loaded editor must show the real titles and identify the current post.');
      const savedOrder = JSON.parse(source.value).posts;
      const leave = editor.querySelector('[data-series-leave]');
      const removeBox = leave.getBoundingClientRect();
      const helpBox = editor.querySelector('#series-content-help').getBoundingClientRect();
      const fieldsBox = editor.querySelector('[data-post-picker-controls]').getBoundingClientRect();
      const selectionBox = editor.querySelector('[data-series-selection]').getBoundingClientRect();
      assert(!leave.hidden && removeBox.height >= 44, 'The current post needs an easy-to-reach remove action.');
      assert(Math.abs(fieldsBox.left - selectionBox.left) <= 1 && Math.abs(fieldsBox.right - selectionBox.right) <= 1 &&
        fieldsBox.top - removeBox.bottom >= 19.5, 'The picker must have the full width below the removal action.');
      if (innerWidth >= 1100) {
        assert(removeBox.left - helpBox.right >= 12 &&
          Math.abs((removeBox.top + removeBox.bottom) - (helpBox.top + helpBox.bottom)) <= 2 &&
          Math.abs(removeBox.right - selectionBox.right) <= 1,
          `Series removal must sit at the right of the header row. ${JSON.stringify({removeBox, helpBox, selectionBox})}`);
      } else {
        assert(removeBox.top - helpBox.bottom >= 15.5 &&
          Math.abs(fieldsBox.left - removeBox.left) <= 1,
          `Stacked Series removal must have space above and below. ${JSON.stringify({removeBox, fieldsBox, helpBox})}`);
      }
      const selection = editor.querySelector('[data-series-selection]');
      const pending = editor.querySelector('[data-series-leave-pending]');
      const undo = editor.querySelector('[data-series-undo-leave]');
      const heading = editor.querySelector('[data-series-selection-heading]');
      const headingBox = heading.getBoundingClientRect();
      assert(undo.hidden && pending.hidden, 'Only the remove action should be available before staging removal.');
      const savedSeriesID = form.elements.seriesID.value;
      leave.click();
      assert(JSON.parse(source.value).posts.join() === savedOrder.filter(id => id !== 'SOURCE_ID').join() &&
        selection.hidden && !pending.hidden && leave.hidden && !undo.hidden && document.activeElement === undo &&
        !editor.querySelector('[data-series-unsaved]').hidden,
        'Remove must hide the editor and stage only the current post, preserving the other members and their order.');
      const undoBox = undo.getBoundingClientRect();
      const pendingHeadingBox = heading.getBoundingClientRect();
      assert(Math.abs(removeBox.left - headingBox.left - (undoBox.left - pendingHeadingBox.left)) <= 1 &&
        Math.abs(removeBox.top - headingBox.top - (undoBox.top - pendingHeadingBox.top)) <= 1 &&
        Math.abs(removeBox.width - undoBox.width) <= 1 && Math.abs(removeBox.height - undoBox.height) <= 1,
        'Undo removal must occupy the same space as the remove action.');
      const submitted = new FormData(form);
      assert(submitted.get('seriesID') === savedSeriesID && submitted.get('series') === source.value,
        'Hiding the Series editor must not drop the staged update from the post submission.');
      undo.click();
      assert(!selection.hidden && pending.hidden && undo.hidden && !leave.hidden && document.activeElement === leave &&
        JSON.parse(source.value).posts.join() === savedOrder.join() && editor.querySelector('[data-series-unsaved]').hidden,
        'Undo must restore the current post at its original position and reopen the editing controls.');
      set(editor.querySelector('[data-post-picker-title]'), 'Discard this series name');
      rows().find(row => row.querySelector('strong').textContent === 'New series member').querySelector('button:last-child').click();
      const rowRemove = rows().find(row => row.dataset.postPickerId === 'SOURCE_ID').querySelector('button:last-child');
      rowRemove.focus();
      rowRemove.click();
      assert(selection.hidden && !pending.hidden && document.activeElement === undo,
        'Removing the current post from its row must use the same pending state and keep focus on Undo.');
      const reader = new DOMParser().parseFromString(await (await fetch('/post/s/series-starting-point')).text(), 'text/html');
      assert(reader.querySelector('.series-navigation'), 'Staging removal must not change the saved series yet.');
      sessionStorage.setItem('series-peer', reader.querySelector('.series-navigation [rel="next"]').pathname);
      sessionStorage.setItem('series-stage', 'member-left');
      form.requestSubmit();
      return;
    }
    if (sessionStorage.getItem('series-stage') === 'member-left') {
      await wait(() => document.querySelector('.post-heading h1')?.textContent === 'Unsaved post title');
      assert(!document.querySelector('.series-navigation'), 'Saving must remove this post from the series.');
      const peer = new DOMParser().parseFromString(await (await fetch(sessionStorage.getItem('series-peer'))).text(), 'text/html');
      const peers = peer.querySelector('.series-navigation');
      assert(peers?.textContent.includes('Part 1 of 3') && peers.textContent.includes('New series member') &&
        peers.textContent.includes('Recovered series name') && !peers.textContent.includes('Unsaved post title'),
        'Saving removal must keep the saved series name and other membership, ignoring staged edits.');
      sessionStorage.removeItem('series-peer');
      sessionStorage.removeItem('series-stage');
      await report('PASS');
      return;
    }
    if (sessionStorage.getItem('series-stage') === 'view') {
      await wait(() => document.querySelector('.series-navigation') && document.querySelector('.post-heading h1')?.textContent === 'Unsaved post title');
      assert(document.querySelector('.series-navigation').textContent.includes('Recovered series name'), 'Saving a post must preserve its separate series membership.');
      const navigation = document.querySelector('.series-navigation');
      assert(navigation.querySelector('details').open, 'The series list must start expanded.');
      if (innerWidth < 768) assert(navigation.querySelector('.series-neighbors > div').getBoundingClientRect().height === 0, 'A missing previous post must not leave an empty mobile row.');
      const response = await fetch(navigation.querySelector('[rel="next"]').href);
      const middle = new DOMParser().parseFromString(await response.text(), 'text/html').querySelector('.series-navigation');
      navigation.replaceWith(middle);
      const previous = middle.querySelector('[rel="prev"]').getBoundingClientRect();
      const next = middle.querySelector('[rel="next"]').getBoundingClientRect();
      assert(innerWidth < 768 ? next.top >= previous.bottom + 16 : Math.abs(previous.top - next.top) < 1, 'Series neighbors must stack with spacing on mobile and share a row on wider screens.');
      assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Series navigation must fit the viewport.');
      middle.querySelector('summary').click();
      assert(!middle.querySelector('details').open, 'Readers must still be able to collapse the series list.');
      sessionStorage.removeItem('series-stage');
      await htmx.ajax('GET', '/post/create', {target: '#article-content', swap: 'innerHTML'});
      await wait(() => postForm()?.querySelector('.CodeMirror') && panel()?.querySelector('[data-series-find]'));
      const post = postForm();
      set(post.elements.title, 'New series member');
      post.querySelector('.CodeMirror').CodeMirror.setValue('A new post joins the shared series in one save.');
      post.querySelector('[name="published"][value="on"]').checked = true;
      post.querySelector('[name="published"][value="on"]').dispatchEvent(new Event('change', {bubbles: true}));
      panel().querySelector('details').open = true;
      panel().querySelector('[data-series-find]').click();
      const find = panel().querySelector('[data-series-search]');
      const matches = panel().querySelector('[data-series-search-results]');
      const searchStatus = panel().querySelector('[data-series-search-status]');
      assert(matches.hidden && !matches.children.length, 'Finding a series must not preload all series.');
      if (innerWidth === 320) {
        const nativeFetch = window.fetch;
        const requests = [];
        let stale;
        window.fetch = (url, options) => {
          const params = new URL(url, location.href).searchParams;
          if (!params.has('q')) return nativeFetch(url, options);
          const query = params.get('q');
          requests.push({query, htmx: options.headers['HX-Request'], params: [...params.keys()]});
          if (query === 'previous search') return new Promise((_, reject) => {
            stale = options.signal;
            stale.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), {once: true});
          });
          if (query === 'unexpected response') return Promise.resolve(new Response('<h1>Sign in</h1>', {headers: {'Content-Type': 'text/html'}}));
          return nativeFetch(url, options);
        };
        set(find, 'previous search');
        await wait(() => stale);
        set(find, 'unexpected response');
        const retry = panel().querySelector('[data-series-search-retry]');
        await wait(() => !retry.hidden);
        assert(stale.aborted && matches.hidden && !matches.children.length && !post.elements.seriesID.value &&
          post.elements.title.value === 'New series member', 'Superseded or unexpected results must not change the editor.');
        assert(requests.length === 2 && requests.every(request => request.htmx === 'true' && request.params.join() === 'q'),
          'Find a series must use HTMX and send no unsaved post fields.');
        window.fetch = nativeFetch;
        retry.click();
        await wait(() => searchStatus.textContent === 'No matching series.');
      }
      set(find, 'Unsaved post title');
      find.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}));
      await wait(() => !matches.hidden && matches.children.length === 1);
      assert(matches.textContent.includes('Recovered series name') && matches.textContent.includes('Unsaved post title') && matches.textContent.includes('4 posts'), 'A member post search must identify its series and show matching post context.');
      assert(document.activeElement === matches.querySelector('button'), 'Enter during a search must focus the matching result once it arrives.');
      find.focus();
      find.dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', bubbles: true, cancelable: true}));
      assert(document.activeElement === matches.querySelector('button'), 'Search results must be reachable from the keyboard.');
      const nativeFetch = window.fetch;
      const requests = [];
      window.fetch = (path, options) => {
        const url = new URL(path, location.href);
        if (url.pathname === '/post/series') requests.push({params: [...url.searchParams.keys()], htmx: options.headers['HX-Request']});
        return nativeFetch(path, options);
      };
      matches.querySelector('button').click();
      await wait(() => post.elements.seriesID.value);
      const staged = JSON.parse(post.elements.series.value).posts.length;
      const titles = [...panel().querySelectorAll('[data-post-picker-id] strong')].map(node => node.textContent);
      assert(requests.length === 1 && requests[0].htmx === 'true' && requests[0].params.join() === 'collection' &&
        titles.length === staged && titles.includes('Unsaved post title') && titles.includes('Series target private draft') && !titles.includes('Selected post'),
        'Selecting an existing series must load every member title in one HTMX request and send no unsaved post fields.');
      window.fetch = nativeFetch;
      assert(staged === 4, `Selecting an existing series must stage its full saved order. Found ${staged} posts.`);
      assert(!panel().querySelector('[data-series-unsaved]').hidden, 'Staged series changes must show as unsaved.');
      sessionStorage.setItem('series-stage', 'joined');
      post.requestSubmit();
      return;
    }
    if (sessionStorage.getItem('series-stage') === 'recover') {
      await wait(() => postForm()?.querySelector('[data-draft-restore]') && !postForm().querySelector('[data-draft-recovery]').hidden);
      postForm().querySelector('[data-draft-restore]').click();
      await wait(() => panel().querySelector('[data-post-picker-title]').value === 'Recovered series name');
      assert(postForm().elements.title.value === 'Unsaved post title' && JSON.parse(postForm().elements.series.value).posts.length === 4, 'One recovery copy must restore both post and series edits.');
      panel().querySelector('details').open = true;
      assert(!panel().querySelector('[data-series-unsaved]').hidden && postForm().querySelectorAll('[data-draft-recovery]').length === 1, 'Series edits must share the post recovery and show their unsaved status.');
      sessionStorage.setItem('series-stage', 'view');
      postForm().requestSubmit();
      return;
    }
    await htmx.ajax('GET', '/post/update/SOURCE_ID', {target: '#article-content', swap: 'innerHTML'});
    history.replaceState(null, '', '/post/update/SOURCE_ID');
    await wait(() => document.querySelector('#post-form .CodeMirror') && panel());
    const post = document.querySelector('#post-form');
    set(post.elements.title, 'Unsaved post title');
    panel().querySelector('details').open = true;
    assert(!panel().querySelector('select') && !panel().querySelector('[data-series-actions]').hidden, 'Unassigned posts must offer explicit actions instead of a dropdown.');
    panel().querySelector('[data-series-find]').click();
    const find = panel().querySelector('[data-series-search]');
    assert(document.activeElement === find && panel().querySelector('[data-series-search-results]').hidden, 'Find a series must focus an empty search without preloaded results.');
    assert(panel().querySelector('[data-series-search-cancel]').getBoundingClientRect().height >= 44, 'Search cancellation must remain easy to tap.');
    find.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}));
    assert(!panel().querySelector('[data-series-actions]').hidden && post.elements.title.value === 'Unsaved post title', 'Canceling search must leave the post unassigned and preserve its writing.');
    panel().querySelector('[data-series-create]').click();
    assert(document.activeElement === panel().querySelector('[data-post-picker-title]'), 'Creating a series must focus its name field.');
    panel().querySelector('[data-series-cancel]').click();
    assert(post.elements.seriesID.value === '' && post.elements.title.value === 'Unsaved post title', 'Canceling a new series must preserve post edits.');
    panel().querySelector('[data-series-create]').click();
    await wait(() => postForm()?.elements.series.hidden && !panel().querySelector('[data-post-picker-results]').hasAttribute('aria-busy'));
    assert(!document.querySelector('dialog[open]') && document.querySelector('#post-form') === post && post.elements.title.value === 'Unsaved post title', 'Opening series settings must preserve the mounted unsaved post.');
    assert(JSON.parse(postForm().elements.series.value).posts[0] === 'SOURCE_ID', 'A new series must include its source post.');
    set(panel().querySelector('[data-post-picker-title]'), 'An ordered guide');
    const search = panel().querySelector('[data-post-picker-search]');
    const results = panel().querySelector('[data-post-picker-results]');
    search.focus();
    await checkCappedResults(search, results);
    set(search, 'Series target');
    await wait(() => !results.hidden && results.children.length === 3);
    for (const option of [...results.children]) option.click();
    assert(JSON.parse(postForm().elements.series.value).posts.length === 4 && !results.hidden, 'The shared picker must add multiple series members without dismissing results.');
    const rows = [...panel().querySelectorAll('[data-post-picker-id]')];
    rows[2].querySelector('button').click();
    assert(JSON.parse(postForm().elements.series.value).posts[1] === rows[2].dataset.postPickerId, 'Movement must change the shared reading order.');
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'The series editor must fit a narrow viewport.');
    assert(panel().closest('form') === post && panel().compareDocumentPosition(post.querySelector('.publication-footer .form-actions')) & Node.DOCUMENT_POSITION_FOLLOWING, 'Series must live inside the post form before its save actions.');
    assert(document.querySelectorAll('form[data-draft-owner]').length === 1 && !panel().querySelector('button[type="submit"]'), 'There must be one save mechanism and one recovery owner.');
    const response = await fetch('/post/id/SOURCE_ID');
    const reader = new DOMParser().parseFromString(await response.text(), 'text/html');
    assert(!reader.querySelector('.series-navigation') && reader.querySelector('.post-heading h1').textContent === 'Series starting point', 'Post and series edits must stay unsaved until the post save.');
    set(panel().querySelector('[data-post-picker-title]'), 'Recovered series name');
    await wait(() => Object.keys(localStorage).some(key => key.includes('/post/SOURCE_ID:') && localStorage.getItem(key).includes('Recovered series name')));
    sessionStorage.setItem('series-stage', 'recover');
    location.reload();
  } catch (error) {
    await report(error.message + '\n' + error.stack + '\n' + JSON.stringify({panel: panel()?.textContent, focus: document.activeElement?.id}));
  }
})();
