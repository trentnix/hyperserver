// Run before DOMContentLoaded so a stalled direct download cannot hide early edits.
(async () => {
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (condition, message) => { if (!condition) throw new Error(message); };
  const ready = new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  try {
    if (sessionStorage.getItem('reopening')) {
      await ready;
      assert(document.querySelector('.CodeMirror') && !document.querySelector('[data-draft-status]').hidden,
        'Reopening after a temporary download failure must restore editing and draft recovery.');
      await report('PASS');
      return;
    }
    const create = 'a[href="/post/create"]';
    if (location.pathname === '/post/manage') {
      await ready;
      document.querySelector(create).click();
    }
    await waitForComponent(() => document.querySelector('#post-title'), 'post form');
    const title = document.querySelector('#post-title');
    if (location.search === '?early') {
      const form = title.form;
      title.focus();
      assert(document.activeElement === title, 'The native form must remain usable when startup fails.');
      const removePreview = location.pathname.startsWith('/post/update/');
      if (removePreview) {
        const reset = form.querySelector('.page-preview [data-image-reset]');
        await waitForComponent(() => reset.getClientRects().length, 'preview image controls');
        assert(form.elements.previewImage.value, 'The post must start with a preview image.');
        reset.click();
      } else {
        title.value = 'Typed before enhancement';
        form.elements.content.value = 'Early Markdown';
        form.elements.published.value = 'on';
      }
      await fetch('/test/release-writing', {method: 'POST'});
      await waitForEditor();
      const key = Object.keys(localStorage).find(key => key.startsWith('hyperserver.blog.draft.v1:'));
      const copy = JSON.parse(localStorage.getItem(key));
      if (removePreview) {
        assert(form.elements.previewImage.value === '', 'Enhancement must preserve the cleared preview.');
        assert(copy?.fields.previewImage === '', 'Clearing only the preview image must create a recovery copy.');
      } else {
        assert(copy?.fields.title === 'Typed before enhancement' && copy.fields.content === 'Early Markdown' && copy.fields.published === 'on',
          'Early edits must be recoverable after enhancement.');
      }
      form.querySelector('.form-actions a').click();
      await waitForComponent(() => document.querySelector('dialog[open] [data-confirm-accept]'), 'unsaved changes warning');
      await report('PASS');
      return;
    }
    const cancel = document.querySelector('.editor-loading a');
    assert(document.body.innerText.includes('Loading writing tools'), 'Explain why the editor is waiting.');
    cancel.focus();
    assert(document.activeElement === cancel && cancel.pathname === '/post/manage', 'Cancel must be available during loading.');
    title.focus();
    assert(document.activeElement !== title, 'Typing before draft tracking starts could become part of the saved baseline.');

    await fetch('/test/release-writing', {method: 'POST'});
    await waitForComponent(() => document.body.innerText.includes('Draft recovery is unavailable'), 'draft recovery warning');
    title.focus();
    assert(document.activeElement === title && !cancel.getClientRects().length, 'A failed download must release the native form.');
    document.querySelector('#post-form .form-actions a').click();
    await waitForComponent(() => document.querySelector('.page-manager') && !document.querySelector('.htmx-settling'), 'management');
    sessionStorage.setItem('reopening', 'yes');
    document.querySelector(create).click();
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
