(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const signOut = () => fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
  const signIn = async root => {
    const link = root.querySelector('[data-editor-feedback-sign-in]');
    assert(link?.getAttribute('href') === '/login' && link.target === '_blank' && link.rel === 'noopener', 'The picker must offer sign-in without leaving the editor.');
    const login = await fetch(link.href, {method: 'POST', redirect: 'manual', body: new URLSearchParams({provider: 'email', email: 'trentnix@gmail.com', password: 'Sample-Password-123!'})});
    assert(login.type === 'opaqueredirect', 'Signing back in must succeed.');
  };
  const query = (input, value) => {
    input.focus();
    input.value = value;
    input.dispatchEvent(new Event('input', {bubbles: true}));
  };
  try {
    const form = document.querySelector('#post-form');
    await waitForComponent(() => form.querySelector('.CodeMirror'), 'post editor');
    query(form.elements.title, 'Keep this draft');
    const related = await addTestComponent(form.querySelector('[data-component-add="related-posts"]'));
    await signOut();
    query(related.querySelector('[data-post-picker-search]'), 'Recovery target');
    const relatedStatus = related.querySelector('[data-post-picker-status]');
    await waitForComponent(() => relatedStatus.querySelector('[data-editor-feedback-sign-in]'), 'Related Content sign-in link');
    relatedStatus.querySelector('a').focus();
    await signIn(relatedStatus);
    relatedStatus.querySelector('button').click();
    await waitForComponent(() => related.querySelector('[data-choice-id]'), 'retried Related Content results');
    related.querySelector('[data-choice-id]').click();
    await closeComponentSettings(form);
    const selection = form.elements.related.value;
    assert(JSON.parse(selection).posts.length === 1, 'Retry must let the author add the result.');

    const series = form.querySelector('[data-series-panel]');
    series.querySelector('details').open = true;
    series.querySelector('[data-series-find]').click();
    await signOut();
    query(series.querySelector('[data-series-search]'), 'Recovery series');
    const searchStatus = series.querySelector('[data-series-search-status]');
    await waitForComponent(() => searchStatus.querySelector('[data-editor-feedback-sign-in]'), 'Series search sign-in link');
    await signIn(searchStatus);
    const choice = () => series.querySelector('[data-series-choice]');
    series.querySelector('[data-series-search-retry]').click();
    await waitForComponent(choice, 'retried Series search');

    await signOut();
    choice().click();
    const seriesStatus = series.querySelector('[data-series-status]');
    await waitForComponent(() => seriesStatus.querySelector('[data-editor-feedback-sign-in]'), 'Series selection sign-in link');
    assert(!form.elements.seriesID.value, 'Failed selection must not stage a series.');
    await signIn(seriesStatus);
    choice().click();
    await waitForComponent(() => form.elements.seriesID.value, 'retried Series selection');
    assert(form.elements.related.value === selection && form.elements.title.value === 'Keep this draft', 'Sign-in recovery must preserve the draft.');
    await report('PASS');
  } catch (error) { await report(String(error) + '\n' + error.stack); }
})();
