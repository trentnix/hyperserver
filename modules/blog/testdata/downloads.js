(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const equalFiles = (left, right) => {
    const values = source => JSON.parse(source).map(entry => [entry.id, entry.label, entry.description || '', entry.size]);
    return JSON.stringify(values(left)) === JSON.stringify(values(right));
  };
  const wait = async predicate => {
    const end = Date.now() + 12000;
    while (!predicate()) {
      if (Date.now() > end) throw new Error('Timed out: ' + predicate);
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  };
  window.addEventListener('error', event => report('Browser error: ' + event.message));
  window.blogConfirm = (_, proceed) => proceed();

  const rows = form => [...form.querySelectorAll('[data-component-row]:not([hidden])')].map(node => node.dataset.componentRow).join(',');

  const stage = sessionStorage.getItem('downloads-stage') || 'create';
  const stages = {create: createPost, recover: recoverAndSave, view: checkSavedPost};
  try {
    await stages[stage]();
  } catch (error) {
    await report(stage + ': ' + error.message + '\n' + error.stack);
  }

  async function createPost() {
    await wait(() => document.querySelector('#post-form .CodeMirror') && document.querySelector('[data-downloads-editor]').hidden);
    const form = document.querySelector('#post-form');
    assert(form.querySelector('[data-album-editor]').hidden, 'Both optional components must start collapsed.');
    form.elements.title.value = 'A post with downloads';
    form.elements.slug.value = 'downloads-review';
    form.querySelector('[data-component-picker] summary').click();
    await addTestComponent(form.querySelector('[data-component-add="file-downloads"]'));
    const section = form.querySelector('[data-downloads-editor]');
    await uploadMixedBatch(form, section);
    editDownloads(form, section);
    await checkUploadRetries(form, section);
    await chooseLibraryFiles(form, section);
    await checkComponentOrder(form, section);
    sessionStorage.setItem('component-order', form.elements.componentOrder.value);
    sessionStorage.setItem('component-body', form.elements.content.value.trimEnd());
    form.dispatchEvent(new Event('input', {bubbles: true}));
    await wait(() => [...Object.keys(localStorage)].some(key => key.startsWith('hyperserver.blog.draft.v1:') && localStorage.getItem(key).includes('A long download name')));
    sessionStorage.setItem('downloads-source', form.elements.downloads.value);
    sessionStorage.setItem('downloads-stage', 'recover');
    location.reload();
  }

  async function uploadMixedBatch(form, section) {
    const upload = section.querySelector('[data-download-upload]');
    assert(!section.hidden && document.activeElement === upload, 'Adding downloads must focus Upload.');
    assert(!form.querySelector('[data-component-add="file-downloads"]').hidden && !form.querySelector('[data-component-picker]').hidden, 'The picker must allow adding another downloads component.');
    const input = section.querySelector('[data-download-files]');
    assert(input.multiple && section.querySelector('.downloads-controls').getBoundingClientRect().height >= 44, 'Uploads need a visible touch-sized control and multiple file selection.');
    const files = new DataTransfer();
    files.items.add(new File(['First attachment content'], 'First notes.txt', {type: 'text/plain'}));
    files.items.add(new File(['Second attachment content'], 'Second notes.txt', {type: 'application/pdf'}));
    files.items.add(new File(['This is not a PDF'], 'Invalid.pdf', {type: 'application/pdf'}));
    input.files = files.files;
    input.dispatchEvent(new Event('change', {bubbles: true}));
    assert(form.dataset.uploading && form.querySelector('[data-publication-save]').disabled, 'Save must wait for the entire upload batch.');
    await wait(() => !form.dataset.uploading);
    assert(JSON.parse(form.elements.downloads.value).length === 2, 'A failed file must retain successful uploads. Client MIME must not decide content type.');
    assert(section.querySelector('[data-downloads-status]').textContent.includes('Invalid.pdf'), 'The failed upload must identify the file.');
    assert(!form.elements.content.required, 'A file component must allow a post without body text.');
  }

  function editDownloads(form, section) {
    const first = section.querySelector('[data-downloads-list] li');
    const name = first.querySelector('input');
    assert(name.required && name.maxLength === 240 && name.pattern === '.*\\S.*' && name.labels.length === 1,
      'Template-backed download names must retain validation and a visible label.');
    const inertName = section.querySelector('[data-download-row-template]').content.querySelector('input');
    assert(!inertName.form && ![...form.elements].includes(inertName), 'Unused template fields must not participate in form validation or submission.');
    name.value = '   ';
    name.dispatchEvent(new Event('input', {bubbles: true}));
    form.requestSubmit();
    assert(name.getAttribute('aria-invalid') === 'true' && document.activeElement === name || !name.validity.valid, 'A blank display name must block submission.');
    name.value = 'A long download name that wraps without stretching the layout across the screen';
    name.dispatchEvent(new Event('input', {bubbles: true}));
    assert(!name.hasAttribute('aria-invalid') && !document.getElementById(name.id + '-error'), 'Correcting a name must clear its field error.');
    const description = first.querySelector('textarea');
    assert(description.maxLength === 1000 && description.rows === 1 && description.labels.length === 1,
      'Template-backed descriptions must retain their length limit, compact size, and label.');
    description.value = 'A description with enough words to wrap on mobile.\nA second line stays with its file.';
    description.dispatchEvent(new Event('input', {bubbles: true}));
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Download controls must not overflow the viewport.');
    first.querySelector('[data-direction="down"]').click();
    assert(JSON.parse(form.elements.downloads.value)[1].label === name.value, 'File details must move with their file.');
    const remove = section.querySelector('[data-downloads-list] li button:last-child');
    remove.click();
    assert(JSON.parse(form.elements.downloads.value).length === 1 && !section.querySelector('[data-downloads-recovery]').hidden, 'Removing a file must offer Undo.');
    section.querySelector('[data-download-undo]').click();
    assert(JSON.parse(form.elements.downloads.value).length === 2, 'Undo must restore the file.');
  }

  async function checkUploadRetries(form, section) {
    const beforeUploadChecks = form.elements.downloads.value;
    const originalFetch = window.fetch;
    const proxyError = status => new Response('<h1>Upload rejected</h1>', {status, headers: {'Content-Type': 'text/html'}});
    const failures = [
      proxyError(413), proxyError(429),
      Response.json({error: 'Another file is uploading.'}, {status: 429}),
      new Response('Unavailable', {status: 503}),
      new Response('{', {headers: {'Content-Type': 'application/json'}}),
      null // Network failure
    ];
    try {
      for (const failure of failures) {
        await retryFailedBatch(form, section, originalFetch, failure);
        form.elements.downloads.value = beforeUploadChecks;
        form.elements.downloads.dispatchEvent(new Event('change', {bubbles: true}));
      }
    } finally {
      window.fetch = originalFetch;
    }
    form.elements.downloads.value = 'invalid';
    form.elements.downloads.dispatchEvent(new Event('change', {bubbles: true}));
    form.dispatchEvent(new Event('blog:uploads-finished'));
    assert(!form.elements.downloads.hidden && !section.querySelector('[data-downloads-list]').children.length,
      'Upload completion must not restore stale rows over an invalid source.');
    form.elements.downloads.value = beforeUploadChecks;
    form.elements.downloads.dispatchEvent(new Event('change', {bubbles: true}));
  }

  async function retryFailedBatch(form, section, originalFetch, failure) {
    const input = section.querySelector('[data-download-files]');
    const existing = JSON.parse(form.elements.downloads.value);
    const uploads = ['First upload.txt', 'Second upload.txt', 'Third upload.txt'].map((label, index) => ({
      id: String(index + 1).repeat(64) + '.txt', label, size: label.length
    }));
    const attempts = [];
    let releaseFailure;
    let retrying = false;
    window.fetch = (url, options) => {
      if (new URL(url.url || url, location.href).pathname !== '/post/files/upload') return originalFetch(url, options);
      const filename = options.body.get('file').name;
      attempts.push(filename);
      if (filename === 'Second upload.txt' && !retrying) {
        return new Promise((resolve, reject) => {
          releaseFailure = () => {
            if (failure) resolve(failure);
            else reject(new TypeError('Test network failure'));
          };
        });
      }
      return Promise.resolve(Response.json(uploads.find(entry => entry.label === filename)));
    };
    const field = section.querySelector(failure?.status === 429 ? '[data-downloads-list] textarea' : '[data-downloads-list] input');
    const row = field.closest('li');
    if (field.value.length < 6) {
      field.value = 'Upload focus check';
      field.dispatchEvent(new Event('input', {bubbles: true}));
    }
    field.focus();
    field.setSelectionRange(1, 4);
    const batch = new DataTransfer();
    for (const {label} of uploads) batch.items.add(new File([label], label, {type: 'text/plain'}));
    input.files = batch.files;
    input.dispatchEvent(new Event('change', {bubbles: true}));
    await wait(() => releaseFailure);
    assert(field.isConnected && field.closest('li') === row && document.activeElement === field && field.selectionStart === 1 && field.selectionEnd === 4,
      `Adding an uploaded file must preserve existing fields, focus, and selection: connected=${field.isConnected}, row=${field.closest('li') === row}, focused=${document.activeElement === field}, selection=${field.selectionStart}:${field.selectionEnd}.`);
    field.value += ' Edited during upload';
    existing[0][field.matches('textarea') ? 'description' : 'label'] = field.value;
    field.dispatchEvent(new Event('input', {bubbles: true}));
    field.setSelectionRange(2, 6);
    releaseFailure();
    await wait(() => !form.dataset.uploading);
    const hasFiles = added => equalFiles(form.elements.downloads.value, JSON.stringify([...existing, ...added]));
    assert(attempts.join(',') === 'First upload.txt,Second upload.txt' && hasFiles([uploads[0]]),
      'A failed request must pause the batch without losing completed uploads.');
    assert(document.activeElement === field && field.selectionStart === 2 && field.selectionEnd === 6 && field.value.endsWith(' Edited during upload'),
      'Finishing an upload batch must preserve authored fields and caret selection.');
    retrying = true;
    section.querySelector('[data-upload-retry]').click();
    await wait(() => !form.dataset.uploading && attempts.length === 4);
    assert(attempts.join(',') === 'First upload.txt,Second upload.txt,Second upload.txt,Third upload.txt',
      'Retry must upload only failed and unattempted files.');
    assert(form.elements.title.value === 'A post with downloads' && hasFiles(uploads),
      'Retry must preserve the draft, file details and order, and add every remaining attachment.');
  }

  async function chooseLibraryFiles(form, section) {
    const confirmOriginal = window.blogConfirm;
    let leaveWarnings = 0;
    window.blogConfirm = () => { leaveWarnings++; };
    const requests = {mode: 'expired'};
    const fileRequest = event => interceptFileRequest(event.detail.ctx, requests);
    document.addEventListener('htmx:before:request', fileRequest);
    try {
      section.querySelector('[data-download-browse]').click();
      const library = document.querySelector('.download-library');
      const search = library.querySelector('input[type="search"]');
      const retry = library.querySelector('[data-upload-retry]');
      const confirm = library.querySelector('[data-file-confirm]');
      const loaded = () => !library.querySelector('#file-library-results').hasAttribute('aria-busy');
      const searchFiles = async (query, {submit = false} = {}) => {
        search.value = query;
        search.dispatchEvent(new Event('input', {bubbles: true}));
        if (submit) search.form.requestSubmit();
        await wait(() => loaded() && library.querySelector('[data-file-results]')?.dataset.fileQuery === query);
      };
      const picker = {library, search, retry, confirm, loaded, searchFiles, requests};
      await retryExpiredSearch(picker);
      checkLibraryLayout(library);
      const selected = await selectAcrossPages(picker);
      await checkSearchFailures(picker, form);
      confirm.click();
      await wait(() => !document.querySelector('.download-library'));
      const addedIDs = JSON.parse(form.elements.downloads.value).slice(2).map(file => file.id);
      assert(addedIDs.join() === selected.join(), 'The picker must add the selected files in selection order across pages and filters.');
      await cancelPendingSearch(section, requests);
      assert(leaveWarnings === 0, 'Browsing files must not trigger unsaved-edit warnings.');
    } finally {
      window.blogConfirm = confirmOriginal;
      document.removeEventListener('htmx:before:request', fileRequest);
    }
  }

  function interceptFileRequest(ctx, requests) {
    if (!ctx.sourceElement.matches('#file-library-search')) return;
    if (requests.mode === 'expired') ctx.fetch = () => Promise.resolve(new Response('', {status: 401}));
    if (requests.mode === 'redirect') ctx.fetch = () => Promise.resolve(new Response('', {status: 200, headers: {'HX-Redirect': '/login', 'HX-Trigger': 'unexpected-file-event'}}));
    if (requests.mode === 'network') ctx.fetch = () => Promise.reject(new TypeError('Test file connection failure'));
    if (requests.mode === 'unavailable') ctx.fetch = () => Promise.resolve(new Response('<div data-file-picker-error>Library unavailable.</div>', {status: 503, headers: {'Content-Type': 'text/html'}}));
    if (requests.mode === 'pending') {
      requests.pending = ctx;
      ctx.fetch = () => new Promise((_, reject) => ctx.request.signal.addEventListener('abort', () => reject(new DOMException('Canceled', 'AbortError')), {once: true}));
    }
  }

  async function retryExpiredSearch({library, search, retry, loaded, searchFiles, requests}) {
    await wait(() => !retry.hidden);
    assert(retry.textContent === 'Retry loading files', 'Library recovery must name the action it retries.');
    assert(library.querySelector('[data-file-status] a[target="_blank"]')?.getAttribute('href') === '/login', 'Expired access must offer sign-in in another tab without leaving the editor.');
    search.value = 'Library guide';
    requests.mode = 'success';
    retry.click();
    assert(library.open, 'Retry must keep the file library open.');
    await wait(() => loaded() && library.querySelector('input[type="checkbox"]'));
    assert(search.value === 'Library guide' && library.querySelectorAll('li').length === 1,
      'Retry must reload files and preserve the current search.');
    await searchFiles('');
  }

  function checkLibraryLayout(library) {
    const cancelFiles = library.querySelector('[data-file-cancel]');
    const addFiles = library.querySelector('[data-file-confirm]');
    const libraryActions = [cancelFiles, addFiles];
    assert(libraryActions[0].classList.contains('button-secondary') && libraryActions.every(button => {
      const style = getComputedStyle(button);
      return !style.textDecorationLine.includes('underline') && parseFloat(style.borderTopWidth) >= 1 && button.getBoundingClientRect().height >= 44;
    }), 'Cancel and Add must use the standard secondary and primary button styles with touch-sized targets.');
    const heading = library.querySelector('h2').getBoundingClientRect();
    const cancelBounds = cancelFiles.getBoundingClientRect();
    const addBounds = addFiles.getBoundingClientRect();
    const footer = library.querySelector('footer').getBoundingClientRect();
    const footerPadding = parseFloat(getComputedStyle(library.querySelector('footer')).paddingRight);
    assert(cancelFiles.closest('header') && cancelBounds.left >= heading.right && cancelBounds.top < heading.bottom && cancelBounds.bottom > heading.top,
      'Cancel must sit beside the chooser heading at the upper right.');
    assert(addFiles.closest('footer') && Math.abs(addBounds.right - (footer.right - footerPadding)) < 1 && addBounds.top >= footer.top,
      'The primary action must sit at the lower right.');
    assert(library.querySelector('[data-file-selection]').textContent === '0 files selected' && !library.querySelector('[data-file-selection]').hidden,
      'The footer must show the selection count even before a file is selected.');
    const fileList = library.querySelector('.download-library-list');
    const fileBody = library.querySelector('.download-library-body');
    fileList.style.minHeight = fileBody.clientHeight * 2 + 'px';
    fileBody.scrollTop = fileBody.scrollHeight;
    assert(fileBody.scrollTop > 0 && cancelFiles.getBoundingClientRect().top === cancelBounds.top && addFiles.getBoundingClientRect().top === addBounds.top,
      'Scrolling a long file list must leave Cancel and Add in place.');
    fileList.style.removeProperty('min-height');
    fileBody.scrollTop = 0;
    const choices = [...library.querySelectorAll('li')];
    const attached = choices.filter(row => row.querySelector('input').disabled);
    assert(attached.length === 2 && attached.every(row => row.querySelector('small').textContent === 'Already added'),
      'Files already attached to this component must be marked and unavailable for duplicate selection.');
  }

  async function selectAcrossPages(picker) {
    const {library, searchFiles, confirm} = picker;
    await searchFiles('Report');
    const firstReport = library.querySelector('li input');
    firstReport.click();
    await changePage(picker, 2, 'network');
    const lastReport = library.querySelector('li input');
    assert(library.querySelectorAll('li').length === 1 && lastReport.value !== firstReport.value, 'Page two must show the final matching report.');
    lastReport.click();
    await changePage(picker, 1);
    assert(library.querySelector('input:checked')?.value === firstReport.value && confirm.textContent === 'Add 2 files', 'Paging lost pending selections.');
    await retryChangedQuery(picker);
    // Submit before the input delay expires, then return to the previous query after paging.
    await searchFiles('Report', {submit: true});
    await changePage(picker, 2, 'unavailable');
    assert(library.querySelector('input:checked')?.value === lastReport.value, 'Returning to page two must restore the checked report.');
    await searchFiles('Library');
    assert(library.querySelector('[data-file-results]').dataset.filePage === '1', 'A new search must reset pagination.');
    const choice = library.querySelector('li');
    assert(choice.textContent.includes('Library guide') && library.querySelectorAll('li').length === 1, 'HTMX search must render only matching files.');
    choice.querySelector('input').click();
    await searchFiles('No file has this name');
    assert(library.querySelector('#file-library-results [role="status"]').textContent === 'No matching files.' && !confirm.disabled,
      'An unmatched search must explain the empty list and preserve selections.');
    await searchFiles('');
    assert(library.querySelector('input[data-file-label="Library guide.txt"]:checked'), 'Selections must survive replacement of the search results.');
    return [firstReport.value, lastReport.value, choice.querySelector('input').value];
  }

  async function changePage({library, search, retry, loaded, requests}, number, failure) {
    const fileBody = library.querySelector('.download-library-body');
    const button = library.querySelector(`.media-pagination button[value="${number}"]`);
    button.scrollIntoView();
    button.focus();
    if (failure) requests.mode = failure;
    button.click();
    if (failure) {
      await wait(() => !retry.hidden);
      const bounds = fileBody.getBoundingClientRect();
      const feedback = library.querySelector('[data-file-status]');
      if (failure === 'unavailable') assert(feedback.textContent.includes('Library unavailable.'), 'Keep the server error visible.');
      assert(document.activeElement === retry && feedback.getBoundingClientRect().top >= bounds.top &&
        retry.getBoundingClientRect().bottom <= bounds.bottom, 'A failed page request must bring the error and focused Retry button into view.');
      requests.mode = 'success';
      retry.click();
    }
    await wait(() => loaded() && library.querySelector('[data-file-results]')?.dataset.filePage === String(number));
    assert(search.value === 'Report' && document.activeElement === search, 'Paging must keep the filter and return focus to search.');
  }

  async function retryChangedQuery({library, search, retry, loaded, requests}) {
    requests.mode = 'network';
    const next = library.querySelector('.media-pagination button[value="2"]');
    search.value = 'Library';
    search.dispatchEvent(new Event('input', {bubbles: true}));
    assert(next.disabled, 'Old page controls must be disabled while waiting for the new search.');
    await wait(() => !retry.hidden);
    assert(next.disabled && retry.value === '1' && document.activeElement === search, 'A failed search must keep old pages disabled without interrupting typing.');
    requests.mode = 'success';
    retry.click();
    await wait(() => loaded() && library.querySelector('[data-file-results]')?.dataset.fileQuery === 'Library');
    assert(library.querySelectorAll('li').length === 1, 'Retry must start the changed search on page one.');
  }

  async function checkSearchFailures({library, search, retry, confirm, loaded, searchFiles, requests}, form) {
    requests.mode = 'network';
    library.querySelector('#file-library-search').requestSubmit();
    await wait(() => !retry.hidden);
    assert(!confirm.disabled && library.querySelector('input:checked') && library.querySelector('[data-file-status]').textContent.includes('selections are unchanged'), 'Failed searches must keep previous results and selections.');
    let unexpectedEvent = false;
    library.addEventListener('unexpected-file-event', () => { unexpectedEvent = true; });
    requests.mode = 'redirect';
    library.querySelector('#file-library-search').requestSubmit();
    await wait(() => !retry.hidden);
    assert(library.open && form.isConnected && !unexpectedEvent && library.querySelector('input:checked'), 'A navigation response must not redirect, trigger events, or clear selections.');
    requests.mode = 'success';
    retry.focus();
    retry.click();
    await wait(() => loaded() && retry.hidden);
    assert(document.activeElement === search && library.querySelector('input:checked'), 'Keyboard retry must retain focus in the chooser and restore checked selections.');
    requests.mode = 'pending';
    library.querySelector('#file-library-search').requestSubmit();
    await wait(() => requests.pending);
    const superseded = requests.pending;
    requests.mode = 'success';
    await searchFiles('Library guide');
    assert(superseded.request.signal.aborted && library.querySelector('input:checked'), 'A newer search must cancel the pending request without losing selections.');
  }

  async function cancelPendingSearch(section, requests) {
    requests.mode = 'pending';
    requests.pending = undefined;
    const browseFiles = section.querySelector('[data-download-browse]');
    browseFiles.focus();
    browseFiles.click();
    await wait(() => requests.pending);
    document.querySelector('.download-library [data-file-cancel]').click();
    await wait(() => !document.querySelector('.download-library'));
    assert(requests.pending.request.signal.aborted && document.activeElement === browseFiles, 'Cancel must abort requests and restore focus.');
  }

  async function checkComponentOrder(form, section) {
    const saved = form.elements.downloads.value;
    await removeTestComponent(section.querySelector('[data-component-remove]'));
    assert(section.hidden && !form.elements.downloads.value, 'Removing downloads must clear the submission.');
    await undoTestComponent(form.querySelector('[data-component-undo="file-downloads"]'));
    assert(!section.hidden && form.elements.downloads.value === saved, 'Component Undo must restore all names and descriptions.');
    form.querySelector('[data-component-picker] summary').click();
    await addTestComponent(form.querySelector('[data-component-add="photo-album"]'));
    assert(!form.querySelector('[data-component-picker]').hidden && !form.querySelector('[data-component-add="pdf-preview"]').hidden, 'The picker must keep PDF preview available after adding photos and downloads.');
    form.querySelector('[data-album-browse]').click();
    await wait(() => document.querySelector('.media-browser [data-media-select]'));
    document.querySelector('.media-browser [data-media-select]').click();
    document.querySelector('[data-media-add-selected]').click();
    await wait(() => form.elements.album.value && !document.querySelector('.media-browser'));
    await closeComponentSettings(form);
    const order = () => rows(form);
    assert(order() === 'file-downloads,photo-album' && form.elements.componentOrder.value === '["file-downloads","photo-album"]', 'Components must appear in the order they were added.');
    await moveTestComponent(section, 'down');
    assert(order() === 'photo-album,file-downloads', 'Component move controls must change the visible and submitted order.');
    await moveTestComponent(section, 'up');
    await removeTestComponent(section.querySelector('[data-component-remove]'));
    assert(order() === 'photo-album', 'Removing a component must remove it from the order.');
    await undoTestComponent(form.querySelector('[data-component-undo="file-downloads"]'));
    assert(order() === 'file-downloads,photo-album' && form.elements.downloads.value === saved, 'Undo must restore the component at its original position.');
    await removeTestComponent(section.querySelector('[data-component-remove]'));
    const replacement = await addTestComponent(form.querySelector('[data-component-add="file-downloads"]'));
    await closeComponentSettings(form);
    assert(replacement.dataset.componentId && order() === 'photo-album' && replacement.closest('dialog').open,
      'An empty replacement must stay in the dialog without adding it to the post.');
    replacement.closest('dialog').querySelector('[data-component-cancel]').click();
    await undoTestComponent(form.querySelector('[data-component-undo="file-downloads"]'));
    assert(order() === 'file-downloads,photo-album' && form.elements.downloads.value === saved,
      'Discarding the replacement must keep the original component’s Undo available.');
    await closeComponentSettings(form);
  }

  async function recoverAndSave() {
    await wait(() => document.querySelector('[data-draft-recovery]') && !document.querySelector('[data-draft-recovery]').hidden);
    document.querySelector('[data-draft-restore]').click();
    const form = document.querySelector('#post-form');
    await wait(() => !form.querySelector('[data-downloads-editor]').hidden && !form.querySelector('[data-album-editor]').hidden);
    assert(equalFiles(form.elements.downloads.value, sessionStorage.getItem('downloads-source')), 'Recovery must retain file names, descriptions, and order.');
    assert(!form.elements.content.required, 'Recovered components must allow an empty body.');
    await wait(() => rows(form) === 'file-downloads,photo-album');
    assert(form.elements.componentOrder.value === sessionStorage.getItem('component-order'), 'Recovery must restore component order as well as contents.');
    sessionStorage.setItem('downloads-stage', 'view');
    form.requestSubmit();
  }

  async function checkSavedPost() {
    await wait(() => document.querySelector('.file-downloads a') && document.querySelector('[data-album-photo]'));
    const links = [...document.querySelectorAll('.file-downloads a')];
    assert(document.querySelector('.file-downloads').compareDocumentPosition(document.querySelector('.photo-album')) & Node.DOCUMENT_POSITION_FOLLOWING, 'Saved components must render in the order they were added.');
    for (const card of links) {
      assert(card.classList.contains('file-download-card') && card.querySelector('.file-download-type').textContent.trim() === 'TXT' && card.querySelector('.file-download-action svg'), 'Downloads need a clear format badge and download action.');
      assert(card.getBoundingClientRect().height >= 72 && card.getBoundingClientRect().width <= innerWidth, 'Download cards must be touch-sized and fit the viewport.');
    }
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Download names and descriptions must wrap without horizontal scrolling.');
    assert(links.length === 5 && links.every(link => link.getAttribute('hx-boost') === 'false'), 'All downloads must render as ordinary download links.');
    const response = await fetch(links[0].href);
    assert(response.ok && response.headers.get('Content-Disposition').startsWith('attachment'), 'Download links must serve attachments.');
    await reopenSavedPost();
    await report('PASS');
  }

  async function reopenSavedPost() {
    await htmx.ajax('GET', document.querySelector('a[href^="/post/update/"]').getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
    await wait(() => document.querySelector('[data-downloads-list] input'));
    const form = document.querySelector('#post-form');
    assert(equalFiles(form.elements.downloads.value, sessionStorage.getItem('downloads-source')) && form.elements.content.value.trimEnd() === sessionStorage.getItem('component-body'), 'Editing must restore the component markers and settings.');
    assert(!form.querySelector('[data-album-editor]').hidden && !form.querySelector('[data-downloads-editor]').hidden, 'Both saved components must stay visible.');
    await wait(() => rows(form) === 'file-downloads,photo-album');
    assert(form.elements.componentOrder.value === sessionStorage.getItem('component-order'), 'The saved editor must match reader order.');
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Saved components must fit the viewport.');
    componentRowIn(form, 'file-downloads').querySelector('[data-component-edit]').click();
    form.querySelector('[data-download-browse]').click();
    await wait(() => document.querySelector('.download-library input[type="checkbox"]'));
    await htmx.ajax('GET', '/post/manage', {target: '#article-content', swap: 'innerHTML'});
    await wait(() => !document.querySelector('.download-library'));
    assert(!document.querySelector('dialog[open]'), 'Replacing an editor must close its file picker.');
  }
})();
