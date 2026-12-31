// Use the real editor, HTMX, and browser storage to exercise recovery and failures.
(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  if (location.search.includes('draft-peer')) return;
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (condition, message) => { if (!condition) throw new Error(message); };
  const wait = async (predicate, diagnostics = () => '') => {
    const deadline = Date.now() + 12000;
    while (!predicate()) {
      if (Date.now() > deadline) throw new Error('Timed out: ' + predicate.toString() + '\n' + diagnostics());
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  };
  const change = (form, name, value) => {
    const field = form.elements[name];
    if (field instanceof RadioNodeList) [...field].find(radio => radio.value === value).click();
    else if (field.type === 'checkbox') field.checked = value;
    else field.value = value;
    form.dispatchEvent(new Event('input', {bubbles: true}));
  };
  const ready = async () => {
    await wait(() => document.querySelector('.CodeMirror') && document.querySelector('[data-draft-status]:not([hidden])'));
    await wait(() => !document.querySelector('#article-content').classList.contains('htmx-settling'));
    const form = document.querySelector('form[data-draft-owner]');
    const status = form.querySelector('[data-draft-status]');
    const controls = form.querySelector('[type="submit"]').closest('.form-actions');
    assert(status.getBoundingClientRect().top >= controls.getBoundingClientRect().bottom, 'Routine recovery status must sit below the save controls.');
    assert(parseFloat(getComputedStyle(status).fontSize) < parseFloat(getComputedStyle(form).fontSize), 'Routine recovery status must use quieter typography than the form.');
    return form;
  };
  const copies = (form, storage = localStorage) => Object.keys(storage).filter(key => key.startsWith('hyperserver.blog.draft.v1:' + form.dataset.draftOwner + ':' + new URL(form.action).pathname + ':'));
  const recoveryDetails = form => JSON.stringify({
    status: form.querySelector('[data-draft-status]')?.textContent,
    keys: copies(form, form.ownerDocument.defaultView.localStorage)
  });
  const saved = async form => wait(() => form.querySelector('[data-draft-status]').textContent === 'Saved locally. Use Save to apply changes.', () => recoveryDetails(form));
  const chooseCopy = (form, title) => {
    const choice = form.querySelector('[data-draft-choice]');
    const option = [...choice.options].find(option => option.textContent.includes(title));
    assert(choice.getClientRects().length && option, 'Missing recovery choice for ' + title);
    choice.selectedIndex = option.index;
    choice.dispatchEvent(new Event('input', {bubbles: true}));
    choice.dispatchEvent(new Event('change', {bubbles: true}));
  };
  const prompts = [];
  let consent = false;
  window.blogConfirm = (options, proceed) => { prompts.push(options.message); if (consent) queueMicrotask(proceed); };
  window.addEventListener('error', event => report('Browser error: ' + event.message));
  document.addEventListener('htmx:after:request', event => {
    const {ctx} = event.detail;
    if (ctx.response.headers.get('HX-Trigger') !== 'blog:content-saved') return;
    const unload = new Event('beforeunload', {cancelable: true});
    window.dispatchEvent(unload);
    if (unload.defaultPrevented) {
      event.preventDefault();
      report('Successful post/page save must clear the unsaved-edit warning before HTMX redirects.');
      return;
    }
    // A confirmed save covers only the submitted snapshot, not later edits.
    const title = ctx.sourceElement.elements.title;
    const savedTitle = title.value;
    title.value += ' — edited while saving';
    const changedUnload = new Event('beforeunload', {cancelable: true});
    window.dispatchEvent(changedUnload);
    title.value = savedTitle;
    window.dispatchEvent(new Event('beforeunload', {cancelable: true}));
    if (!changedUnload.defaultPrevented) {
      event.preventDefault();
      report('Edits outside the saved snapshot must retain the unsaved-edit warning.');
    }
  });

  // Each full-page navigation resumes the scenario in the new document.
  const stage = sessionStorage.getItem('recovery-stage') || 'login';
  const stages = {
    login,
    'logged-in': openEditor,
    editor: writeNewPost,
    recover: recoverNewPost,
    'post-saved': repeatRestore,
    'restored-post-saved': saveWithOtherEditors,
    'existing-post-saved': restoreIndependentEdit,
    'peer-restored': checkDiscardAndPageRecovery,
    'page-saved': checkRecoveryFailures
  };
  try {
    await stages[stage]();
  } catch (error) {
    await report(stage + ': ' + error.message + '\n' + error.stack);
  }

  function login() {
    document.querySelector('#email').value = 'trentnix@gmail.com';
    document.querySelector('#password').value = 'Sample-Password-123!';
    sessionStorage.setItem('recovery-stage', 'logged-in');
    document.querySelector('#login-form').requestSubmit();
  }

  function openEditor() {
    sessionStorage.setItem('recovery-stage', 'editor');
    location.assign('/post/create');
  }

  async function openPeer(path) {
    const peer = document.createElement('iframe');
    peer.src = path + '?draft-peer=1';
    document.body.append(peer);
    // CodeMirror appears before DOMContentLoaded initializes recovery. Wait
    // for the peer document and recovery before simulating its first edit.
    await wait(
      () => peer.contentDocument?.readyState === 'complete' &&
        peer.contentDocument.querySelector('.CodeMirror')?.CodeMirror &&
        peer.contentDocument.querySelector('[data-draft-status]:not([hidden])'),
      () => JSON.stringify({
        readyState: peer.contentDocument?.readyState,
        status: peer.contentDocument?.querySelector('[data-draft-status]')?.textContent
      })
    );
    return {peer, peerForm: peer.contentDocument.querySelector('#post-form')};
  }

  async function writeNewPost() {
    const form = await ready();
    assert(form.querySelector('[data-draft-recovery]').hidden, 'An empty editor must not show a recovery banner.');
    change(form, 'title', 'Recovered post');
    change(form, 'summary', 'Recovered summary');
    change(form, 'slug', 'invalid slug');
    form.querySelector('.CodeMirror').CodeMirror.setValue('Unsaved **writing**.');
    await saved(form);
    assert(copies(form).length === 1, 'Editing must create one recovery copy.');
    const key = copies(form)[0];
    sessionStorage.setItem('copy-key', key);
    const draft = JSON.parse(localStorage.getItem(key));
    assert(draft.fields.content === 'Unsaved **writing**.' && draft.fields.summary === 'Recovered summary', 'Recovery omitted Markdown or metadata.');
    await checkLeaveWarnings(form, key);
    await checkIndependentNewPost(form, key, draft);
    seedLegacyCopy(key, draft);
    sessionStorage.setItem('recovery-stage', 'recover');
    consent = true;
    const reload = document.createElement('a');
    reload.href = '/post/create';
    document.body.append(reload);
    reload.click();
  }

  async function checkLeaveWarnings(form, key) {
    // Reject ordinary navigation, HTMX navigation, Account, and browser unload.
    document.querySelector('.account-nav a[href="/pages"]').click();
    await Promise.resolve();
    document.querySelector('#site-menu a[href="/about"]').click();
    await Promise.resolve();
    document.querySelector('.site-header a[href="/auth/account"]').click();
    await Promise.resolve();
    assert(prompts.length === 3 && location.pathname === '/post/create', 'Unsaved navigation did not ask for consent.');
    const unload = new Event('beforeunload', {cancelable: true});
    window.dispatchEvent(unload);
    assert(unload.defaultPrevented, 'Unsaved reload or close must request the native warning.');

    form.noValidate = true;
    form.requestSubmit();
    await Promise.resolve();
    const pendingUnload = new Event('beforeunload', {cancelable: true});
    window.dispatchEvent(pendingUnload);
    assert(pendingUnload.defaultPrevented, 'An in-flight save suppressed the unsaved-edit warning.');
    await wait(() => form.querySelector('#editor-errors').textContent.includes('slug'));
    assert(localStorage.getItem(key), 'Failed save removed its recovery copy.');
  }

  async function checkIndependentNewPost(form, key, draft) {
    const {peer, peerForm} = await openPeer('/post/create');
    peerForm.querySelector('.CodeMirror').CodeMirror.setValue('Writing in another tab.');
    await saved(peerForm);
    await wait(() => copies(form).length === 2,
      () => 'Original: ' + recoveryDetails(form) + '\nPeer: ' + recoveryDetails(peerForm));
    assert(JSON.parse(localStorage.getItem(key)).fields.content === draft.fields.content, 'Another editor overwrote this copy.');
    const peerKey = copies(form).find(candidate => candidate !== key);
    assert(JSON.parse(localStorage.getItem(peerKey)).fields.content === 'Writing in another tab.', 'The peer recovery copy must contain its own edits.');
    peer.remove();
    localStorage.removeItem(peerKey);
  }

  function seedLegacyCopy(key, draft) {
    const scope = key.slice(0, key.lastIndexOf(':') + 1);
    localStorage.setItem(scope + 'expired', JSON.stringify({...draft, saved: 1}));
    localStorage.setItem(scope + 'broken', '{invalid');
    const foreign = 'hyperserver.blog.draft.v1:other-account:/post:copy';
    localStorage.setItem(foreign, JSON.stringify({...draft, saved: Date.now() + 1000, fields: {...draft.fields, title: 'Someone else'}}));
    // Copies from before publication and preview controls must remain recoverable.
    for (const field of ['published', 'schedule', 'publishDate', 'publishTime', 'previewImage']) delete draft.fields[field];
    localStorage.setItem(key, JSON.stringify(draft));
  }

  async function recoverNewPost() {
    const form = await ready();
    assert(form.elements.title.value === '', 'Recovery must not silently overwrite editor fields.');
    assert(!form.querySelector('[data-draft-recovery]').hidden, 'Reload did not offer recovery.');
    assert(copies(form).length === 1, 'Expired or malformed copies remain available.');
    const stored = JSON.parse(localStorage.getItem(sessionStorage.getItem('copy-key')));
    assert(!('published' in stored.fields) && !('previewImage' in stored.fields), 'Navigation rewrote the legacy copy.');
    // Recovery must use the editor boundary, not the vendor's DOM back-reference.
    const wrapper = form.querySelector('.CodeMirror');
    const editor = wrapper.CodeMirror;
    delete wrapper.CodeMirror;
    form.querySelector('[data-draft-restore]').click();
    await Promise.resolve();
    assert(form.elements.title.value === 'Recovered post' && form.elements.summary.value === 'Recovered summary', 'Restoring lost title or summary, or used another account\'s copy.');
    assert(form.elements.slug.placeholder === 'recovered-post', 'Restoring a title did not refresh the slug suggestion.');
    assert(editor.getValue() === 'Unsaved **writing**.', 'Restoring did not update the visible editor.');
    wrapper.CodeMirror = editor;
    assert(form.elements.published.value === '', 'Older recovery changed the current publication setting.');
    assert(form.elements.previewImage.value === '', 'Older recovery changed the current preview selection.');
    change(form, 'slug', 'recovered-post');
    sessionStorage.setItem('recovery-stage', 'post-saved');
    form.requestSubmit();
  }

  async function repeatRestore() {
    assert(location.pathname === '/post/s/recovered-post', 'Explicit save failed to create the draft.');
    assert(!localStorage.getItem(sessionStorage.getItem('copy-key')), 'Successful save did not remove the restored copy.');
    assert(Object.keys(localStorage).filter(key => key.includes(':/post:') && !key.includes('other-account')).length === 0, 'Successful save retained its own recovery copy.');
    assert((await fetch('/post/s/recovered-post', {credentials: 'omit'})).status === 404, 'Recovery published a private post.');

    const editURL = document.querySelector('a[href^="/post/update/"]').getAttribute('href');
    await htmx.ajax('GET', editURL, '#article-content');
    let editor = await ready();
    change(editor, 'title', 'Repeated restore');
    await saved(editor);
    const key = copies(editor)[0];
    const original = localStorage.getItem(key);
    consent = true;
    for (let visit = 0; visit < 3; visit++) {
      await htmx.ajax('GET', editURL, '#article-content');
      editor = await ready();
      editor.querySelector('[data-draft-restore]').click();
      assert(editor.elements.title.value === 'Repeated restore', 'Restore did not recover the edit.');
      assert(copies(editor).length === 1 && localStorage.getItem(key) === original,
        'Restoring without editing must keep a single unchanged copy.');
    }
    sessionStorage.setItem('recovery-stage', 'restored-post-saved');
    editor.requestSubmit();
  }

  async function saveWithOtherEditors() {
    const editURL = document.querySelector('a[href^="/post/update/"]').getAttribute('href');
    await htmx.ajax('GET', editURL, '#article-content');
    const editor = await ready();
    assert(editor.elements.title.value === 'Repeated restore' && !copies(editor).length && editor.querySelector('[data-draft-recovery]').hidden,
      'Saving a repeatedly restored edit must leave no recovery prompt.');
    change(editor, 'title', 'An abandoned edit');
    await saved(editor);
    const key = copies(editor)[0];
    const copy = localStorage.getItem(key);
    localStorage.setItem(key + '-older', copy);
    localStorage.setItem(key + '-changed', copy);
    const unrelated = 'hyperserver.blog.draft.v1:' + editor.dataset.draftOwner + ':/post/other:copy';
    localStorage.setItem(unrelated, copy);
    consent = true;
    await htmx.ajax('GET', editURL, '#article-content');
    await wait(() => !editor.isConnected);
    const reopened = await ready();
    assert(!reopened.querySelector('[data-draft-recovery]').hidden, 'An existing post must offer its older copies before saving.');
    reopened.noValidate = true;
    change(reopened, 'title', '');
    reopened.requestSubmit();
    await wait(() => reopened.querySelector('#editor-errors').textContent.includes('title'));
    assert(localStorage.getItem(key) && localStorage.getItem(key + '-older'), 'A rejected save must keep earlier copies.');
    change(reopened, 'title', 'Save over earlier recovery');
    sessionStorage.setItem('recovery-stage', 'existing-post-saved');
    sessionStorage.setItem('existing-editor', editURL);
    sessionStorage.setItem('existing-recovery', key);
    sessionStorage.setItem('unrelated-recovery', unrelated);
    // A second editor starts writing before the first submits.
    const {peer, peerForm} = await openPeer(editURL);
    change(peerForm, 'title', 'Independent peer edit');
    await saved(peerForm);
    const otherKey = copies(peerForm).find(id => JSON.parse(localStorage.getItem(id)).fields.title === 'Independent peer edit');
    assert(otherKey, 'The second editor must have a recovery copy before the first submits.');
    sessionStorage.setItem('independent-editor-key', otherKey);
    peer.remove();
    const rememberedCopy = JSON.parse(copy);
    const newerCopy = JSON.stringify({...rememberedCopy, saved: Date.now() + 1000, fields: {...rememberedCopy.fields, content: 'Written in another editor during the save.'}});
    document.addEventListener('htmx:before:response', event => {
      const {ctx} = event.detail;
      if (ctx.sourceElement === reopened && ctx.response.headers.get('HX-Trigger') === 'blog:content-saved') {
        localStorage.setItem(key + '-new', newerCopy);
        localStorage.setItem(key + '-changed', newerCopy);
      }
    }, {capture: true, once: true});
    reopened.requestSubmit();
  }

  async function restoreIndependentEdit() {
    const postEditURL = sessionStorage.getItem('existing-editor');
    const key = sessionStorage.getItem('existing-recovery');
    const unrelated = sessionStorage.getItem('unrelated-recovery');
    assert(localStorage.getItem(key) && localStorage.getItem(key + '-older'), 'Saving must preserve copies that were offered but never restored.');
    const otherKey = sessionStorage.getItem('independent-editor-key');
    assert(JSON.parse(localStorage.getItem(otherKey))?.fields.title === 'Independent peer edit',
      'Saving the first editor removed the second editor’s recovery copy.');
    for (const suffix of ['-new', '-changed']) {
      assert(JSON.parse(localStorage.getItem(key + suffix))?.fields.content === 'Written in another editor during the save.', 'Save must preserve recovery copies created or changed after its request started.');
    }
    assert(localStorage.getItem(unrelated), 'Saving one post must leave another post’s recovery copy available.');
    await htmx.ajax('GET', postEditURL, '#article-content');
    const reopened = await ready();
    const choice = reopened.querySelector('[data-draft-choice]');
    assert(choice.options.length === 5 && !choice.selectedOptions[0].textContent.includes('Independent peer edit'),
      'Offer all five copies, newest first. Got ' + [...choice.options].map(option => option.textContent).join(', '));
    chooseCopy(reopened, 'Independent peer edit');
    assert(reopened.elements.title.value === 'Save over earlier recovery', 'Choosing a copy must leave the editor unchanged until Restore.');
    reopened.querySelector('[data-draft-restore]').click();
    assert(reopened.elements.title.value === 'Independent peer edit', 'The independent edit must still be recoverable.');
    document.addEventListener('htmx:before:response', () => {
      const source = JSON.parse(localStorage.getItem(otherKey));
      source.fields.title = 'Newer peer edit';
      localStorage.setItem(otherKey, JSON.stringify(source));
    }, {capture: true, once: true});
    sessionStorage.setItem('recovery-stage', 'peer-restored');
    reopened.requestSubmit();
  }

  async function checkDiscardAndPageRecovery() {
    const postEditURL = sessionStorage.getItem('existing-editor');
    const unrelated = sessionStorage.getItem('unrelated-recovery');
    const otherKey = sessionStorage.getItem('independent-editor-key');
    assert(JSON.parse(localStorage.getItem(otherKey))?.fields.title === 'Newer peer edit', 'A restored copy changed during save must survive.');
    localStorage.removeItem(otherKey);
    const key = sessionStorage.getItem('existing-recovery');
    for (const suffix of ['', '-older', '-new', '-changed']) {
      assert(localStorage.getItem(key + suffix), 'Saving a restored copy must preserve the alternatives.');
      localStorage.removeItem(key + suffix);
    }
    await discardIndividualCopies(postEditURL, unrelated);
    await recoverPublishedPage();
  }

  async function discardIndividualCopies(postEditURL, unrelated) {
    const {peer, peerForm} = await openPeer(postEditURL);
    change(peerForm, 'title', 'A recovery copy from another editor');
    await saved(peerForm);
    const peerKey = copies(peerForm)[0];
    const raw = localStorage.getItem(peerKey);
    const peerCopy = JSON.parse(raw);
    const older = {...peerCopy, saved: peerCopy.saved - 1000, fields: {...peerCopy.fields, title: 'Older edit', content: 'First paragraph'}};
    localStorage.setItem(peerKey + '-older', JSON.stringify(older));
    localStorage.setItem(peerKey + '-gone', JSON.stringify({...older, fields: {...older.fields, content: 'Alternate <strong>opening</strong>'}}));
    await htmx.ajax('GET', postEditURL, '#article-content');
    const discard = await ready();
    // An unchanged editor leaving the page must not invalidate the offered snapshot.
    const peerWindow = peer.contentWindow;
    peerWindow.dispatchEvent(new peerWindow.Event('beforeunload', {cancelable: true}));
    assert(localStorage.getItem(peerKey) === raw, 'Passive persistence changed an unchanged copy.');
    checkMissingSelection(discard, peerKey);
    consent = true;
    chooseCopy(discard, 'Older edit');
    discard.querySelector('[data-draft-discard]').click();
    await Promise.resolve();
    assert(localStorage.getItem(peerKey) && !localStorage.getItem(peerKey + '-older'), 'Discard must remove only the selected older copy.');
    assert(!discard.querySelector('[data-draft-recovery]').hidden && !discard.querySelector('[data-draft-choice]').getClientRects().length, 'A single remaining copy needs no selector.');
    discard.querySelector('[data-draft-discard]').click();
    await Promise.resolve();
    assert(copies(discard).length === 0 && discard.querySelector('[data-draft-recovery]').hidden, 'Discarding the last copy must dismiss recovery.');
    assert(localStorage.getItem(unrelated), 'Discard must preserve recovery for other posts.');
    assert(peerForm.elements.title.value === 'A recovery copy from another editor', 'Discard must leave the open editor’s text intact.');
    peerWindow.dispatchEvent(new peerWindow.Event('beforeunload', {cancelable: true}));
    assert(copies(discard).length === 0, 'Leaving another editor must not recreate a discarded copy without new edits.');
    await htmx.ajax('GET', postEditURL, '#article-content');
    const withoutRecovery = await ready();
    assert(withoutRecovery.querySelector('[data-draft-recovery]').hidden, 'A discarded older copy must not reappear on reopening.');
    change(peerForm, 'title', 'Written after discard');
    await saved(peerForm);
    assert(localStorage.getItem(peerKey), 'New edits must create a fresh recovery copy after discard.');
    peer.remove();
    localStorage.removeItem(peerKey);
    localStorage.removeItem(unrelated);
  }

  function checkMissingSelection(discard, peerKey) {
    assert(!discard.querySelector('[data-draft-recovery]').hidden, 'The editor must offer earlier copies for this post.');
    const picker = discard.querySelector('[data-draft-choice]');
    chooseCopy(discard, 'First paragraph');
    chooseCopy(discard, 'Alternate <strong>opening</strong>');
    consent = false;
    discard.querySelector('[data-draft-discard]').click();
    assert(prompts.at(-1).includes(picker.selectedOptions[0].text), 'Discard confirmation must identify the selected copy.');
    localStorage.removeItem(peerKey + '-gone');
    discard.querySelector('[data-draft-restore]').click();
    assert(picker.selectedIndex === -1 && discard.querySelector('[data-draft-description]').textContent.includes('no longer available'),
      'If the selected copy disappears, explain why it could not be restored.');
    assert(discard.querySelector('[data-draft-restore]').disabled && discard.querySelector('[data-draft-discard]').disabled,
      'A different copy must require an explicit selection.');
  }

  async function recoverPublishedPage() {
    const about = new DOMParser().parseFromString(await (await fetch('/about')).text(), 'text/html');
    const editURL = about.querySelector('a[href^="/pages/update/"]').getAttribute('href');
    await htmx.ajax('GET', editURL, '#article-content');
    const form = await ready();
    change(form, 'title', 'Recovered About');
    change(form, 'summary', 'Page summary');
    change(form, 'displayOrder', '7');
    change(form, 'childrenDisplay', 'list');
    assert(form.querySelector('[type="submit"]').textContent === 'Save changes', 'Published page must start with Save changes.');
    change(form, 'published', '');
    form.querySelector('.CodeMirror').CodeMirror.setValue('Unpublished changes to an existing page.');
    await saved(form);
    // Image uploads block submission, so pressing Save must not waive the leave warning.
    form.dataset.uploading = 'true';
    form.requestSubmit();
    await Promise.resolve();
    delete form.dataset.uploading;
    const blockedUnload = new Event('beforeunload', {cancelable: true});
    window.dispatchEvent(blockedUnload);
    assert(blockedUnload.defaultPrevented, 'A blocked save suppressed the unsaved-edit warning.');
    const publicAbout = await (await fetch('/about', {credentials: 'omit'})).text();
    assert(!publicAbout.includes('Recovered About'), 'Autosave changed the published page.');
    form.querySelector('.form-actions a').click();
    await Promise.resolve();
    assert(form.isConnected, 'Rejected Cancel left the editor.');
    consent = true;
    form.querySelector('.form-actions a').click();
    await wait(() => !form.isConnected && !document.querySelector('#article-content').classList.contains('htmx-settling'));
    const restored = await restoreStalePage(form, editURL);
    await checkStorageQuota(restored);
    await retryStalePageSave(restored, form.elements.version.value);
  }

  async function restoreStalePage(form, editURL) {
    // Set the legacy format after leaving, so the editor's final save cannot
    // overwrite it before recovery is tested.
    for (const key of copies(form)) {
      const copy = JSON.parse(localStorage.getItem(key));
      copy.fields.published = false;
      localStorage.setItem(key, JSON.stringify(copy));
    }
    const concurrentSave = await fetch(form.action, {method: 'POST', headers: {'HX-Request': 'true'}, body: new URLSearchParams({
      title: 'About changed on the server', slug: 'about', content: 'A separately saved version.', childrenDisplay: 'hidden', published: 'on', version: form.elements.version.value
    })});
    assert(concurrentSave.ok, 'Unable to prepare a changed server version.');
    await htmx.ajax('GET', editURL, '#article-content');
    const restored = await ready();
    assert(restored.elements.title.value === 'About changed on the server' && restored.querySelector('[data-draft-description]').textContent.includes('server version or initial settings have changed'), 'Stale recovery must disclose changed server content without replacing it.');
    restored.querySelector('[data-draft-restore]').click();
    await Promise.resolve();
    assert(restored.elements.title.value === 'Recovered About' && restored.elements.summary.value === 'Page summary' && restored.elements.displayOrder.value === '7', 'Page recovery lost metadata.');
    assert(restored.elements.childrenDisplay.value === 'list' && restored.querySelector('[name="published"][value=""]').checked, 'Page recovery lost its select or publication choice.');
    assert(restored.querySelector('[type="submit"]').textContent === 'Move to drafts', 'Restoring a draft choice must update the save action.');
    return restored;
  }

  async function checkStorageQuota(restored) {
    const setItem = Storage.prototype.setItem;
    Storage.prototype.setItem = function(key, value) {
      if (key.startsWith('hyperserver.blog.draft.v1:')) throw new DOMException('Storage full', 'QuotaExceededError');
      return setItem.call(this, key, value);
    };
    const failure = restored.querySelector('[data-draft-status]');
    try {
      change(restored, 'title', 'Storage failure does not lose writing');
      await wait(() => restored.querySelector('[data-draft-status]').textContent.includes('could not be saved'));
      assert(failure.classList.contains('draft-status--error') && getComputedStyle(failure).animationName === 'none', 'Recovery failures must remain visible and distinct from routine status.');
      change(restored, 'summary', 'Another edit while storage is unavailable');
      assert(failure.textContent.includes('could not be saved') && failure.classList.contains('draft-status--error'), 'Typing must not hide a recovery failure.');
      assert(restored.elements.title.value === 'Storage failure does not lose writing', 'Storage failure changed the editor.');
    } finally {
      Storage.prototype.setItem = setItem;
    }
    change(restored, 'title', 'Recovered About');
    change(restored, 'published', 'on');
    assert(restored.querySelector('[type="submit"]').textContent === 'Save changes', 'Returning to Publish must restore Save changes.');
    await saved(restored);
    assert(!failure.classList.contains('draft-status--error'), 'A successful recovery save must clear the failure style.');
  }

  async function retryStalePageSave(restored, staleVersion) {
    const pageKey = copies(restored)[0];
    const pagePeer = pageKey + '-peer';
    const copy = JSON.parse(localStorage.getItem(pageKey));
    localStorage.setItem(pagePeer, JSON.stringify({...copy, fields: {...copy.fields, title: 'Separate page edit'}}));
    // Submit the version from before the concurrent save, then retry with the current one.
    const currentVersion = restored.elements.version.value;
    restored.elements.version.value = staleVersion;
    restored.requestSubmit();
    await wait(() => restored.querySelector('#editor-errors').textContent.includes('A newer version was saved'));
    assert(copies(restored).length === 3 && localStorage.getItem(pagePeer), 'A stale save must preserve the restored, edited and independent page copies.');
    restored.elements.version.value = currentVersion;
    sessionStorage.setItem('page-peer', pagePeer);
    sessionStorage.setItem('recovery-stage', 'page-saved');
    restored.requestSubmit();
  }

  async function checkRecoveryFailures() {
    const peer = sessionStorage.getItem('page-peer');
    const pageKeys = Object.keys(localStorage).filter(key => key.startsWith(peer.slice(0, peer.lastIndexOf(':') + 1)));
    assert(pageKeys.length === 1 && pageKeys[0] === peer, 'Page save must clear the restored and submitted copies only.');
    assert(location.pathname === '/about' && document.querySelector('h1').textContent === 'Recovered About', 'Explicit page save failed.');
    const {selectedKey, originalCopy, newerKey} = await checkDiscardRetry();
    await checkRemovedCopy(newerKey);
    await restoreWithoutStorage(selectedKey, originalCopy);
    await report('PASS');
  }

  async function checkDiscardRetry() {
    await htmx.ajax('GET', '/post/create', '#article-content');
    const form = await ready();
    form.querySelector('.CodeMirror').CodeMirror.setValue('Discard this recovery copy.');
    await saved(form);
    const selectedKey = copies(form)[0];
    const originalCopy = JSON.parse(localStorage.getItem(selectedKey));
    consent = true;
    form.querySelector('.form-actions a').click();
    await wait(() => !form.isConnected && !document.querySelector('#article-content').classList.contains('htmx-settling'));
    const newerKey = selectedKey + '-newer';
    const newer = JSON.stringify({...originalCopy, saved: Date.now() + 1000, fields: {...originalCopy.fields, title: 'Keep this draft'}});
    localStorage.setItem(newerKey, newer);
    await htmx.ajax('GET', '/post/create', '#article-content');
    const clean = await ready();
    const description = clean.querySelector('[data-draft-description]');
    const discard = clean.querySelector('[data-draft-discard]');
    const choice = clean.querySelector('[data-draft-choice]');
    assert(choice.value === newerKey, 'The newer copy must be offered first.');
    chooseCopy(clean, 'Untitled');
    consent = false;
    discard.click();
    await Promise.resolve();
    assert(copies(clean).length === 2 && !clean.querySelector('[data-draft-recovery]').hidden, 'Rejected discard changed recovery.');
    consent = true;

    // A concurrent edit must survive discard and leave an explanation.
    const changedCopy = JSON.stringify({...originalCopy, fields: {...originalCopy.fields, content: 'Changed in another tab.'}});
    localStorage.setItem(selectedKey, changedCopy);
    discard.click();
    await Promise.resolve();
    assert(localStorage.getItem(selectedKey) === changedCopy && !clean.querySelector('[data-draft-recovery]').hidden, 'Discard deleted a concurrently changed copy.');
    assert(choice.value === selectedKey && description.textContent.includes('changed in another tab'),
      'Refresh must keep the selected key and explain concurrent changes.');

    const status = clean.querySelector('[data-draft-status]');
    const previousStatus = status.textContent;
    discard.scrollIntoView({block: 'center'});
    discard.focus();
    const removeItem = Storage.prototype.removeItem;
    try {
      Storage.prototype.removeItem = function(key) {
        if (key === selectedKey) throw new Error('Storage unavailable');
        return removeItem.call(this, key);
      };
      discard.click();
      await Promise.resolve();
      assert(localStorage.getItem(selectedKey) === changedCopy && choice.value === selectedKey, 'Failed discard must retain the selected copy for retry.');
      const bounds = description.getBoundingClientRect();
      assert(description.classList.contains('draft-status--error') && description.textContent.includes('could not be discarded') &&
        bounds.height && bounds.top >= 0 && bounds.bottom <= innerHeight, 'Discard failure must be visible beside the recovery controls.');
    } finally {
      Storage.prototype.removeItem = removeItem;
    }
    discard.click();
    await Promise.resolve();
    assert(!localStorage.getItem(selectedKey) && localStorage.getItem(newerKey) === newer, 'Retry must discard only the originally selected copy.');
    assert(!clean.querySelector('[data-draft-recovery]').hidden && choice.value === newerKey &&
      description.textContent.includes('An unsaved copy from'), 'The remaining copy must still be available after discard.');
    assert(description.textContent.includes('Browser copy discarded.') && !description.classList.contains('draft-status--error'), 'Retry must clear the error and confirm deletion.');
    assert(status.textContent === previousStatus, 'Discard feedback must leave the autosave status alone.');
    assert(clean.querySelector('.CodeMirror').CodeMirror.getValue() === '', 'Discard modified the clean editor.');
    const count = prompts.length;
    clean.querySelector('.form-actions a').click();
    await wait(() => !clean.isConnected && !document.querySelector('#article-content').classList.contains('htmx-settling'));
    assert(prompts.length === count, 'Unchanged editor warned before closing.');
    return {selectedKey, originalCopy, newerKey};
  }

  async function checkRemovedCopy(newerKey) {
    await htmx.ajax('GET', '/post/create', '#article-content');
    const reopened = await ready();
    assert(!reopened.querySelector('[data-draft-recovery]').hidden, 'Other copies must remain available when reopening the editor.');
    // Another tab may already have removed the offered copy.
    localStorage.removeItem(newerKey);
    reopened.querySelector('[data-draft-discard]').click();
    await Promise.resolve();
    assert(copies(reopened).length === 0 && reopened.querySelector('[data-draft-recovery]').hidden, 'An already-removed copy must dismiss cleanly.');
    assert(reopened.querySelector('[data-draft-description]').textContent.includes('no longer available'), 'Explain the missing copy near the editor title.');
    reopened.querySelector('.form-actions a').click();
    await wait(() => !reopened.isConnected && !document.querySelector('#article-content').classList.contains('htmx-settling'));
  }

  async function restoreWithoutStorage(selectedKey, originalCopy) {
    localStorage.setItem(selectedKey, JSON.stringify(originalCopy));
    await htmx.ajax('GET', '/post/create', '#article-content');
    const failedRestore = await ready();
    const setItem = Storage.prototype.setItem;
    try {
      Storage.prototype.setItem = () => { throw new Error('Storage unavailable'); };
      failedRestore.querySelector('[data-draft-restore]').click();
      await Promise.resolve();
      assert(failedRestore.elements.content.value === originalCopy.fields.content && failedRestore.querySelector('[data-draft-recovery]').hidden, 'Restoring must load the copy and dismiss recovery.');
      const status = failedRestore.querySelector('[data-draft-status]');
      assert(!status.classList.contains('draft-status--error'), 'An unchanged restore must not require a storage write.');
      change(failedRestore, 'title', 'Edited while storage is unavailable');
      await wait(() => status.classList.contains('draft-status--error') && status.textContent.includes('could not be saved'));
      assert(localStorage.getItem(selectedKey), 'A failed local save must retain the original recovery copy.');
    } finally {
      Storage.prototype.setItem = setItem;
    }
  }
})();
