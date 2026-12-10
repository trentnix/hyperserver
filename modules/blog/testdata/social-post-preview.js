(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const end = Date.now() + 12000;
    while (!predicate()) { if (Date.now() > end) throw new Error('Timed out: ' + predicate); await new Promise(resolve => setTimeout(resolve, 25)); }
  };
  const pause = () => new Promise(resolve => setTimeout(resolve, 100));
  const frameReady = async frame => {
    let ready = false;
    const origin = new URL(frame.src).origin;
    const receive = event => { if (event.source === frame.contentWindow && event.origin === origin && event.data === 'test:ready') ready = true; };
    window.addEventListener('message', receive);
    try { await wait(() => { frame.contentWindow.postMessage('test:ready', origin); return ready; }); }
    finally { window.removeEventListener('message', receive); }
  };
  const set = (field, value) => { field.value = value; field.dispatchEvent(new Event('input', {bubbles: true})); };
  try {
    const data = await (await fetch('/test/social-preview-data')).json();
    await wait(() => document.querySelector('[name="socialPost"]').hidden && document.querySelector('#post-form .CodeMirror'));
    const form = document.querySelector('#post-form');
    await addTestComponent(form.querySelector('[data-component-add="social-post"]'));
    const editor = form.querySelector('[data-post-component="social-post"]');
    const source = form.elements.socialPost;
    const url = editor.querySelector('[data-social-post-field="url"]');
    const description = editor.querySelector('[data-social-post-field="description"]');
    const preview = editor.querySelector('[data-social-post-live-preview]');
    const target = preview.querySelector('[data-social-post-preview-content]');
    const status = preview.querySelector('[data-social-post-preview-status]');
    const retry = preview.querySelector('[data-social-post-preview-retry]');
    const card = () => preview.querySelector('.social-post-component, .x-post-component');
    const frame = () => preview.querySelector('iframe');
    const options = [];
    target.addEventListener('htmx:before:request', event => {
      const {ctx} = event.detail;
      options.push(ctx.request);
    });
    async function load(sample) {
      url.focus();
      set(url, sample.URL);
      assert(preview.hidden && !frame(), 'Typing a URL must immediately remove the previous preview.');
      description.focus();
      await wait(() => card());
      preview.scrollIntoView({block: 'center'});
      await wait(() => frame());
      assert(sample.Kind === 'x-post' ? card().classList.contains('x-post-component') : card().dataset.socialProvider === sample.Kind, 'The preview must detect the current platform.');
    }
    for (const sample of data.Samples) {
      await load(sample);
      const before = frame();
      const context = 'Unsaved <markup> & a long description that wraps on a phone.\nMore context.';
      set(description, context);
      assert(card().querySelector('.social-post-description, .x-post-description').textContent === context && !card().querySelector('markup'), 'Description edits must appear safely in the preview.');
      const requests = options.length;
      await pause();
      assert(frame() === before && options.length === requests, 'Description edits must not reload the preview or provider.');
      assert(preview.compareDocumentPosition(description) & Node.DOCUMENT_POSITION_FOLLOWING, 'The preview must precede the description.');
      assert(document.documentElement.scrollWidth <= innerWidth + 1, 'The preview must fit the editor at narrow widths.');
    }
    assert(options.length === data.Samples.length && options.every((request, index) =>
      request.headers['HX-Request'] === 'true' && request.method === 'POST' && request.action === '/post/social-preview' &&
      request.body.toString() === new URLSearchParams({socialPost: JSON.stringify({url: data.Samples[index].URL, imageID: ''})}).toString()),
      'HTMX must send only the preview URL and image, never the post form or description.');
    const reddit = data.Samples.find(sample => sample.Kind === 'reddit-post');
    await load(reddit);
    const picker = editor.querySelector('[data-image-picker]');
    picker.querySelector('[data-media-browse]').click();
    await wait(() => document.querySelector('.media-browser [data-media-select]'));
    document.querySelector('.media-browser [data-media-select]').click();
    await wait(() => !document.querySelector('.media-browser') && card()?.querySelector('[data-social-post-fallback]'));
    preview.scrollIntoView({block: 'center'});
    await wait(() => frame());
    let fallback = card().querySelector('[data-social-post-fallback]');
    assert(!fallback.hidden, 'The unsaved screenshot must appear while the embed loads.');
    await frameReady(frame());
    frame().contentWindow.postMessage('test:render', new URL(frame().src).origin);
    await wait(() => card().querySelector('.social-post-actions').hidden);
    const authored = source.value;
    const dialog = editor.closest('dialog');
    const loaded = frame();
    const frameDocument = loaded.contentWindow;
    let reloaded = false;
    loaded.addEventListener('load', () => { reloaded = true; });
    setTestComponentSource(await addTestComponent(form.querySelector('[data-component-add="video"]')), {url: 'https://youtu.be/M7lc1UVf-VE'});
    assert(form.querySelector('[data-post-component="video"]').closest('dialog') === dialog, 'Different components must share the same settings dialog.');
    await moveTestComponent(editor, 'down');
    componentRowIn(form, 'social-post').querySelector('[data-component-edit]').click();
    await pause();
    assert(frame() === loaded && frame().contentWindow === frameDocument && !reloaded && fallback.hidden && source.value === authored,
      'Moving and reopening a component must preserve its running preview and settings.');
    frame().dispatchEvent(new Event('error'));
    await wait(() => !frame());
    assert(!fallback.hidden && !card().querySelector('.social-post-actions').hidden, 'An embed failure must preserve its screenshot and viewing link.');
    picker.querySelector('[data-image-reset]').click();
    await wait(() => card() && !card().querySelector('[data-social-post-fallback]'));

    const originalFetch = window.fetch;
    let release, held;
    window.fetch = async (...args) => {
      const response = await originalFetch(...args);
      if (args[0] === '/post/social-preview' && !held) {
        held = args[1].signal;
        await new Promise(resolve => { release = resolve; });
      }
      return response;
    };
    url.focus(); set(url, data.Samples[0].URL); description.focus();
    await wait(() => release);
    await load(reddit);
    assert(held.aborted, 'Changing the URL must cancel the pending HTMX request.');
    release();
    await pause();
    assert(card().dataset.socialProvider === reddit.Kind, 'An old response must not replace the current URL preview.');
    for (const [failure, feedback] of [
      [new Response('Choose a supported social post URL.', {status: 422, headers: {'Content-Type': 'text/plain'}}), 'Choose a supported social post URL.'],
      [new Response('<form id="login-form"></form>', {headers: {'Content-Type': 'text/html', 'HX-Redirect': '/login'}}), 'Unable to load the preview. Try again.'],
      [new Response('Unavailable', {status: 503}), 'Unable to load the preview. Try again.'],
    ]) {
      window.fetch = async (...args) => args[0] === '/post/social-preview' ? failure : originalFetch(...args);
      url.focus(); set(url, data.Samples[0].URL); description.focus();
      await wait(() => !retry.hidden);
      assert(status.textContent === feedback && !target.children.length && !preview.querySelector('[data-request-error]') &&
        JSON.parse(source.value).url === data.Samples[0].URL, 'A preview failure must preserve the author input and show one retry message without swapping the response.');
    }

    const timeout = event => { event.detail.ctx.request.timeout = '50ms'; };
    target.addEventListener('htmx:config:request', timeout, {once: true});
    window.fetch = (...args) => args[0] === '/post/social-preview' ? new Promise((_, reject) => {
      args[1].signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), {once: true});
    }) : originalFetch(...args);
    retry.click();
    await wait(() => !retry.hidden);
    assert(status.textContent === 'The preview timed out. Try again.' && !target.children.length, 'A stalled request must time out and offer Retry.');

    window.fetch = originalFetch;
    const context = 'Description edited while the preview was loading.';
    retry.focus();
    retry.click();
    assert(document.activeElement === preview && !preview.hidden, 'Retry must move keyboard focus to the visible preview region.');
    set(description, context);
    await wait(() => card()?.querySelector('.x-post-description')?.textContent === context);
    assert(document.activeElement === preview, 'Loading a retried preview must preserve keyboard focus.');
    await fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
    url.focus(); set(url, reddit.URL); description.focus();
    const signInLink = () => target.querySelector('[data-editor-feedback-sign-in]');
    await wait(() => signInLink() && !retry.hidden);
    const signIn = signInLink();
    assert(signIn.getAttribute('href') === '/login' && signIn.target === '_blank' && signIn.rel === 'noopener' && signIn.getAttribute('hx-boost') === 'false',
      'Preview recovery must offer sign-in in another tab.');
    assert(!card() && editor.closest('dialog').open && document.querySelector('#post-form') === form && description.value === context,
      'Signing out must not replace the editor or modify the draft.');
    const login = await fetch(signIn.href, {method: 'POST', redirect: 'manual', body: new URLSearchParams({provider: 'email', email: 'trentnix@gmail.com', password: 'Sample-Password-123!'})});
    assert(login.type === 'opaqueredirect', 'Signing back in must succeed.');
    retry.click();
    await wait(() => card()?.dataset.socialProvider === reddit.Kind);
    assert(!signInLink() && retry.hidden && description.value === context, 'Retry must restore the preview and keep the draft.');
    const copy = source.value;
    await removeTestComponent(editor.querySelector('[data-component-remove]'));
    assert(preview.hidden && !frame(), 'Removing the component must release its preview.');
    await undoTestComponent(form.querySelector('[data-component-undo="social-post"]'));
    await wait(() => card());
    assert(source.value === copy, 'Undo must restore the unsaved URL and its preview.');
    url.focus(); set(url, 'not a URL'); description.focus();
    await pause();
    assert(preview.hidden && !frame(), 'An invalid or empty URL must not contact a provider.');
    await closeComponentSettings(form);
    const navigation = htmx.ajax('GET', data.EditURL, {target: '#article-content', swap: 'innerHTML'});
    await wait(() => document.querySelector('[data-confirm-accept]'));
    document.querySelector('[data-confirm-accept]').click();
    await navigation;
    await wait(() => document.querySelector('[data-social-post-live-preview] .x-post-component'));
    const savedEditor = document.querySelector('[data-post-component="social-post"]');
    document.querySelector('[data-component-edit="social-post"]').click();
    savedEditor.querySelector('[data-social-post-live-preview]').scrollIntoView({block: 'center'});
    await wait(() => savedEditor.querySelector('iframe'));
    assert(!savedEditor.querySelector('[data-component-unsaved]:not([hidden])'), 'Opening a saved preview must not mark the component as changed.');
    window.dispatchEvent(new PageTransitionEvent('pagehide'));
    assert(!savedEditor.querySelector('iframe'), 'Cached navigation must release preview frames.');
    window.dispatchEvent(new PageTransitionEvent('pageshow'));
    await wait(() => savedEditor.querySelector('iframe'));
    const savedFrame = savedEditor.querySelector('iframe');
    const savedSource = savedEditor.querySelector('textarea[name]').value;
    const second = await addTestComponent(savedEditor.closest('form').querySelector('[data-component-add="social-post"]'));
    assert(second !== savedEditor, 'The second social preview must belong to a different editor panel.');
    setTestComponentSource(second, {url: reddit.URL, description: 'A separate preview.'});
    await wait(() => second.querySelector('[data-social-provider="reddit-post"] .social-post-description')?.textContent === 'A separate preview.');
    assert(savedEditor.querySelector('iframe') === savedFrame && savedEditor.querySelector('textarea[name]').value === savedSource,
      'A preview in a cloned editor panel must not change or reload the first component.');
    await report('PASS');
  } catch (error) { await report(String(error) + '\n' + (error.stack || '')); }
})();
