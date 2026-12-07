(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const deadline = Date.now() + 12000;
    while (!predicate()) {
      if (Date.now() > deadline) throw new Error('Timed out: ' + predicate);
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  };
  const url = 'https://widgets.example.test/demo?theme=light&scale=2';
  const title = 'Interactive chart';
  const description = 'Explore the **yearly changes**.\n\nTry hovering over the chart.';
  const checkFrame = async frame => {
    await wait(() => frame.contentDocument?.querySelector('iframe'));
    const inner = frame.contentDocument.querySelector('iframe');
    assert(frame.title === title && inner.title === title && inner.src === url, 'The embed must preserve the destination and accessible title.');
    assert(inner.sandbox.value === 'allow-scripts' && inner.referrerPolicy === 'no-referrer', 'The provider must run in an isolated frame.');
    assert(frame.getBoundingClientRect().width <= innerWidth && frame.getBoundingClientRect().height >= 280, 'The frame must fit the viewport and allow room to interact.');
  };
  try {
    if (sessionStorage.getItem('embed-saved')) {
      const section = document.querySelector('.web-embed');
      const frame = section.querySelector('iframe');
      frame.scrollIntoView();
      await checkFrame(frame);
      const introduction = section.querySelector('.web-embed-description');
      assert(introduction.querySelector('strong').textContent === 'yearly changes' && introduction.getBoundingClientRect().bottom < frame.getBoundingClientRect().top, 'The Markdown description must appear above the embed.');
      const open = section.querySelector(':scope > p > a');
      assert(open.href === url && open.target === '_blank' && open.textContent === 'Open ' + title, 'Readers must have a direct viewing link.');
      const edit = document.querySelector('a[href^="/post/update/"]');
      await htmx.ajax('GET', edit.getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
      await wait(() => document.querySelector('[data-embed-editor] textarea').hidden);
      assert(document.querySelector('#embed-url').value === url && document.querySelector('#embed-title').value === title && document.querySelector('#embed-description').value === description, 'Editing must restore the saved embed.');
      assert(document.querySelector('#embed-editor-preview').hidden, 'The editor must only load the provider on request.');
      await report('PASS');
      return;
    }

    await wait(() => document.querySelector('#post-form .CodeMirror') && document.querySelector('[name=embed]').hidden);
    const form = document.querySelector('#post-form');
    const section = form.querySelector('[data-embed-editor]');
    const urlField = section.querySelector('#embed-url');
    const titleField = section.querySelector('#embed-title');
    const descriptionField = section.querySelector('#embed-description');
    const preview = section.querySelector('#embed-editor-preview');
    const button = section.querySelector('[data-embed-preview-button]');
    const target = preview.querySelector('[data-embed-preview-content]');
    const status = preview.querySelector('[data-embed-preview-status]');
    const requests = [];
    button.addEventListener('htmx:before:request', event => requests.push(event.detail.ctx.request));
    const set = (field, value) => {
      field.value = value;
      field.dispatchEvent(new Event('input', {bubbles: true}));
    };
    form.elements.title.value = 'Embed review';
    form.elements.slug.value = 'embed-review';
    form.querySelector('[data-component-picker] summary').click();
    await addTestComponent(form.querySelector('[data-component-add=embed]'));
    assert(!section.hidden && document.activeElement === urlField, 'Adding an embed must focus its URL.');
    const urlRect = urlField.getBoundingClientRect();
    const titleRect = titleField.getBoundingClientRect();
    const descriptionEditor = section.querySelector('.compact-markdown-editor');
    const descriptionRect = descriptionEditor.getBoundingClientRect();
    const buttonRect = button.getBoundingClientRect();
    assert(titleRect.top > urlRect.bottom && descriptionRect.top > titleRect.bottom && buttonRect.top > descriptionRect.bottom, 'Fields and Preview must stack in reading order at every viewport width.');
    assert(buttonRect.height >= 44, 'Preview must retain a touch-sized button.');
    set(urlField, url);
    set(titleField, '  ');
    form.requestSubmit();
    await wait(() => document.activeElement === titleField && titleField.getAttribute('aria-invalid') === 'true');
    form.noValidate = true;
    form.requestSubmit();
    await wait(() => section.querySelector('[data-component-error]:not([hidden])')?.textContent.includes('embed title'));
    assert(document.activeElement === titleField && titleField.getAttribute('aria-invalid') === 'true' && !urlField.hasAttribute('aria-invalid'), 'A server-rejected title must be marked and focused.');
    form.noValidate = false;
    set(titleField, title);
    assert(!titleField.hasAttribute('aria-invalid'), 'Editing the title must clear its error.');
    for (const oversized of ['é'.repeat(500), '濫'.repeat(2000)]) {
      set(urlField, 'https://widgets.example.test/' + oversized);
      assert(urlField.validity.valid && urlField.value.length <= urlField.maxLength, 'The URL must fit the input before checking the encoded length.');
      button.click();
      await wait(() => document.activeElement === urlField && urlField.validationMessage.includes('2,048'));
      assert(preview.hidden && !preview.querySelector('iframe') && urlField.hasAttribute('aria-invalid'), 'An oversized URL must get an inline field error before opening the frame.');
    }

    set(urlField, 'https://other.example.test/demo');
    assert(preview.hidden, 'Typing a URL must leave the preview closed.');
    button.click();
    await wait(() => target.textContent.includes('Readers will see a link'));
    const link = preview.querySelector('[data-embed-preview-link]');
    assert(!preview.querySelector('iframe') && link.href === urlField.value && link.target === '_blank', 'An unapproved URL must show an inline status and link without opening a frame.');
    assert(requests.length === 3 && requests.every(request => request.action === '/post/embed-preview' && request.method === 'POST' &&
      request.headers['HX-Request'] === 'true' && [...new URLSearchParams(request.body).keys()].join() === 'url,title'),
      'HTMX must send only the preview URL and title, not the rest of the editor.');

    const originalFetch = window.fetch;
    let release;
    window.fetch = async (path, options) => {
      const response = await originalFetch(path, options);
      if (path === '/post/embed-preview' && !release) await new Promise(resolve => { release = resolve; });
      return response;
    };
    set(urlField, url);
    button.click();
    await wait(() => release);
    const obsolete = requests.at(-1);
    set(urlField, 'https://other.example.test/edited');
    assert(obsolete.signal.aborted && preview.hidden && !target.children.length, 'Editing the URL must cancel and clear the pending preview.');
    button.click();
    await wait(() => target.querySelector('a')?.href.endsWith('/edited'));
    release();
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    assert(!target.querySelector('iframe') && target.querySelector('a').href.endsWith('/edited'), 'An obsolete response must not overwrite the newer preview.');

    window.fetch = (path, options) => path === '/post/embed-preview'
      ? Promise.resolve(new Response('<form id="login-form"></form>', {headers: {'Content-Type': 'text/html', 'HX-Redirect': '/login'}}))
      : originalFetch(path, options);
    set(urlField, url);
    button.click();
    await wait(() => button.textContent === 'Retry preview');
    assert(status.textContent.includes('Try again') && !target.children.length && location.pathname === '/post/create', 'A failed preview must preserve the editor and offer Retry.');
    window.fetch = originalFetch;
    button.focus();
    let releaseTitle;
    window.fetch = async (path, options) => {
      const response = await originalFetch(path, options);
      if (path === '/post/embed-preview') await new Promise(resolve => { releaseTitle = resolve; });
      return response;
    };
    button.click();
    await wait(() => releaseTitle);
    set(titleField, 'Title edited while loading');
    releaseTitle();
    await wait(() => preview.querySelector('iframe'));
    const frame = preview.querySelector('iframe');
    await wait(() => frame.contentDocument?.querySelector('iframe')?.title === 'Title edited while loading');
    assert(frame.title === titleField.value, 'A response must not overwrite a title edited while it was pending.');
    window.fetch = originalFetch;
    set(titleField, title);
    await checkFrame(frame);
    assert(button.getAttribute('aria-expanded') === 'true' && document.activeElement === button, 'The preview button must expose the open state and retain focus after retry.');
    const frameDocument = frame.contentDocument;
    const inner = frameDocument.querySelector('iframe');
    const provider = inner.contentWindow;
    const frameSource = frame.src;
    set(titleField, 'Revised preview title');
    assert(!preview.hidden && frame.src === frameSource && frame.contentDocument === frameDocument && inner.contentWindow === provider && frame.title === titleField.value && inner.title === titleField.value, 'A title edit must update the labels and preserve the running frame.');
    set(titleField, title);
    section.querySelector('.compact-markdown-editor .CodeMirror').CodeMirror.setValue(description);
    assert(!preview.hidden && frame.contentDocument === frameDocument && inner.contentWindow === provider, 'Editing the description must preserve the running preview.');
    button.click();
    assert(preview.hidden && !frame.isConnected, 'Hide preview must close and unload the frame.');

    await fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
    button.click();
    await wait(() => target.querySelector('[data-embed-preview-sign-in]') && button.textContent === 'Retry preview');
    const signIn = target.querySelector('[data-embed-preview-sign-in]');
    assert(signIn.getAttribute('href') === '/login' && signIn.target === '_blank' && signIn.rel === 'noopener' && signIn.getAttribute('hx-boost') === 'false', 'The sign-in link must leave the open editor intact.');
    assert(!target.querySelector('iframe') && section.closest('dialog').open && document.querySelector('#post-form') === form, 'Signing out must not replace or close the editor.');
    const login = await fetch(signIn.href, {method: 'POST', redirect: 'manual', body: new URLSearchParams({provider: 'email', email: 'trentnix@gmail.com', password: 'Sample-Password-123!'})});
    assert(login.type === 'opaqueredirect', 'Signing back in must succeed.');
    button.click();
    await wait(() => target.querySelector('iframe'));
    await checkFrame(target.querySelector('iframe'));
    assert(!target.querySelector('[data-embed-preview-sign-in]') && descriptionField.value === description && form.elements.title.value === 'Embed review',
      'Retry must clear the sign-in prompt and preserve unsaved edits.');
    button.click();

    await removeTestComponent(section.querySelector('[data-component-remove]'));
    await undoTestComponent(form.querySelector('[data-component-undo=embed]'));
    assert(!section.hidden && urlField.value === url && titleField.value === title && descriptionField.value === description && preview.hidden, 'Undo must restore the fields with the preview closed.');
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'The editor must fit at narrow widths.');
    form.querySelector('[name=published][value=on]').checked = true;
    sessionStorage.setItem('embed-saved', 'true');
    form.requestSubmit();
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
