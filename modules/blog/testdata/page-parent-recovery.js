// A proposed parent can disappear or move into the edited page’s own branch.
document.addEventListener('DOMContentLoaded', async () => {
  const report = body => fetch('/test/result', {method: 'POST', body});
  const assert = (ok, message) => { if (!ok) throw Error(message); };
  const wait = async predicate => {
    const deadline = Date.now() + 10000;
    while (!predicate()) {
      if (Date.now() > deadline) throw Error('Timed out waiting for ' + predicate);
      await new Promise(resolve => setTimeout(resolve, 30));
    }
  };
  const open = async path => {
    await htmx.ajax('GET', path, '#article-content');
    await wait(() => document.querySelector('#page-form [data-draft-status]:not([hidden])'));
    return document.querySelector('#page-form');
  };
  const post = (path, fields) => fetch(path, {method: 'POST', body: new URLSearchParams(fields)});
  const reader = path => fetch(path, {credentials: 'omit'});
  try {
    if (location.pathname === '/page/recovered') {
      assert((await reader(location.pathname)).ok, 'The corrected save did not publish the page.');
      return report('PASS');
    }
    window.blogConfirm = (options, proceed) => proceed();
    const options = [...document.querySelector('#page-parent').options];
    const id = slug => options.find(o => o.textContent.startsWith(slug)).value;
    const existing = id('existing');
    for (const editing of [true, false]) {
      const path = editing ? '/pages/update/' + existing : '/pages/create';
      const form = await open(path);
      const parentID = id(editing ? 'moved' : 'draft-parent');
      form.elements.parentID.value = parentID;
      form.elements.title.value = editing ? 'Existing' : 'Recovered';
      form.querySelector('[name="published"][value="on"]').click();
      form.dispatchEvent(new Event('input', {bubbles: true}));
      const hasCopy = () => Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.') &&
        JSON.parse(localStorage.getItem(key)).fields.parentID === parentID);
      await wait(hasCopy);
      const change = editing
        ? await post('/pages/' + parentID, {title: 'moved', parentID: existing, version: '1'})
        : await post('/pages/delete/' + parentID, {version: '1'});
      assert(change.ok, 'Could not change the proposed parent.');
      const restored = await open(path);
      restored.querySelector('[data-draft-restore]').click();
      const parent = restored.elements.parentID;
      assert(new FormData(restored).get('parentID') === parentID && !parent.validity.valid &&
        parent.getAttribute('aria-invalid') === 'true', 'Restore lost the unavailable parent or the field error.');
      restored.requestSubmit();
      const invalid = await post(restored.action, new FormData(restored));
      assert(invalid.status === 422 && hasCopy(), 'The server must reject invalid placement without losing the copy.');
      assert((await reader(editing ? '/page/existing' : '/page/recovered')).status === 404, 'Invalid placement published the page.');
      parent.value = '';
      parent.dispatchEvent(new Event('change', {bubbles: true}));
      assert(parent.validity.valid && !parent.hasAttribute('aria-invalid'), 'Explicit top-level selection did not clear the error.');
      if (!editing) restored.requestSubmit();
    }
  } catch (error) { await report(String(error)); }
});
