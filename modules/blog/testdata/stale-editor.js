(async () => {
  const errors = [];
  addEventListener('error', event => errors.push(event.message));
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  try {
    const form = document.querySelector('#post-form');
    await waitForComponent(() => form.querySelector('.CodeMirror'), 'post editor');
    if (sessionStorage.getItem('stale-editor-stage') === 'reopened') {
      assert(location.search === '?rollout=checked', 'Full navigation must preserve the destination query.');
      assert(errors.length === 0, 'The fresh editor failed to initialize: ' + errors.join(', '));
      assert(form.querySelectorAll('[data-link-fetch]').length === 1, 'The new markup must use only the current Link Preview controls.');
      assert(Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.v1:') && localStorage.getItem(key).includes('Preserve before rollout')),
        'The pre-deploy edit must remain recoverable.');
      let partial = false;
      document.addEventListener('htmx:after:swap', ({detail: {ctx}}) => { if (ctx.target.id === 'article-content') partial = true; });
      await htmx.ajax('GET', '/post/create', {target: '#article-content', swap: 'innerHTML'});
      assert(partial, 'A current editor must keep partial navigation.');
      await report('PASS');
      return;
    }

    form.elements.title.value = 'Preserve before rollout';
    form.elements.title.dispatchEvent(new Event('input', {bubbles: true}));
    const link = document.createElement('a');
    link.href = '/post/create?rollout=checked';
    link.setAttribute('hx-get', link.href);
    link.setAttribute('hx-target', '#article-content');
    form.after(link);
    htmx.process(link);
    let requests = 0;
    document.addEventListener('htmx:config:request', ({detail: {ctx}}) => {
      if (ctx.sourceElement === link) delete ctx.request.headers['X-Blog-Editor-Version'];
    });
    document.addEventListener('htmx:before:request', ({detail: {ctx}}) => { if (ctx.sourceElement === link) requests++; });
    link.click();
    const cancel = () => document.querySelector('dialog[open] [data-confirm-cancel]');
    await waitForComponent(cancel, 'unsaved-edit prompt');
    cancel().click();
    assert(location.search === '' && requests === 0 && form.isConnected, 'Keep editing must not send the stale navigation request.');
    link.click();
    const proceed = () => document.querySelector('dialog[open] [data-confirm-accept]');
    await waitForComponent(proceed, 'unsaved-edit prompt on retry');
    sessionStorage.setItem('stale-editor-stage', 'reopened');
    proceed().click();
  } catch (error) { await report(String(error) + '\n' + error.stack); }
})();
