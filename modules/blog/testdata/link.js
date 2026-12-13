(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const end = Date.now() + 12000;
    while (!predicate()) { if (Date.now() > end) throw new Error('Timed out: ' + predicate); await new Promise(resolve => setTimeout(resolve, 25)); }
  };
  const set = (input, value) => { input.value = value; input.dispatchEvent(new Event('input', {bubbles: true})); };
  const title = 'A thoughtfully chosen title that wraps cleanly across several lines on a narrow phone screen';
  try {
    const stage = sessionStorage.getItem('link-stage');
    if (!stage) {
      await wait(() => document.querySelector('[data-link-editor] [name="link"]').hidden && document.querySelector('#post-form .CodeMirror'));
      const form = document.querySelector('#post-form');
      const section = form.querySelector('[data-link-editor]');
      const fetchButton = section.querySelector('[data-link-fetch]');
      const feedback = section.querySelector('[data-metadata-status]');
      const uploadButton = section.querySelector('[data-image-upload]');
      const uploadInput = section.querySelector('input[type="file"]');
      const imageStatus = section.querySelector('[data-image-status]');
      const showImage = section.querySelector('[data-link-image-toggle] input');
      const selectImage = file => {
        const selection = new DataTransfer();
        selection.items.add(file);
        uploadInput.files = selection.files;
        uploadInput.dispatchEvent(new Event('change', {bubbles: true}));
      };
      const link = () => JSON.parse(form.elements.link.value);
      const url = section.querySelector('#link-url');
      const refresh = async () => {
        fetchButton.click();
        const confirmation = () => document.querySelector('dialog[open] [data-confirm-accept]');
        await wait(confirmation);
        confirmation().click();
      };
      assert(section.hidden && section.querySelector('fieldset').disabled, 'An unused link component must not block post validation.');
      form.elements.title.value = 'Link preview review'; form.elements.slug.value = 'link-preview-review';
      form.querySelector('[data-component-picker] summary').click();
      await addTestComponent(form.querySelector('[data-component-add="link-preview"]'));
      assert(!section.hidden && document.activeElement.id === 'link-url' && !section.querySelector('fieldset').disabled, 'Adding a link must focus its URL and enable its fields.');
      fetchButton.click();
      assert(url.getAttribute('aria-invalid') === 'true' && document.activeElement === url, 'A missing URL must show an inline error and receive focus.');
      set(section.querySelector('#link-url'), 'http://example.test/missing');
      fetchButton.click();
      await wait(() => feedback.querySelector('[role="alert"]')?.textContent.includes('yourself'));
      assert(section.querySelector('#link-url').value === 'http://example.test/missing', 'Failed fetches must preserve manual editing.');
      set(section.querySelector('#link-url'), 'HTTP://example.test/article');
      fetchButton.click();
      await wait(() => section.querySelector('#link-title').value === 'An interesting article');
      assert(url.value === 'HTTP://example.test/article', 'Fetching metadata must not rewrite the author’s destination.');
      set(url, 'http://example.test/article');
      const card = section.querySelector('.link-preview-card');
      const thumbnail = card.querySelector('img');
      assert(JSON.parse(form.elements.link.value).imageID && thumbnail.checkVisibility(), 'Metadata must import a local thumbnail and show a card.');
      assert(!form.elements.content.required, 'Link-only posts must be allowed.');
      set(section.querySelector('#link-title'), title);
      fetchButton.click();
      await wait(() => document.querySelector('[data-confirm-cancel]'));
      const declined = new Promise(resolve => fetchButton.addEventListener('htmx:finally:request', resolve, {once: true}));
      document.querySelector('[data-confirm-cancel]').click();
      await declined;
      assert(section.querySelector('#link-title').value === title, 'Canceling refresh must preserve the author title.');
      await refresh();
      await wait(() => section.querySelector('#link-title').value === 'An interesting article');
      set(section.querySelector('#link-title'), title);
      set(section.querySelector('#link-description'), 'A manually edited description.\nA second line remains readable.');
      showImage.click();
      const importedImageID = link().imageID;
      assert(link().hideImage && !thumbnail.checkVisibility() && !thumbnail.hasAttribute('src'), 'The image toggle must change the saved setting and preview.');
      let release;
      fetchButton.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        assert(ctx.request.body.toString() === new URLSearchParams({url: 'http://example.test/article'}).toString(), 'Send only the link URL.');
        const send = ctx.fetch;
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          await new Promise(resolve => { release = resolve; });
          return response;
        };
      }, {once: true});
      await refresh();
      await wait(() => release);
      const description = section.querySelector('#link-description');
      assert(fetchButton.disabled && uploadButton.matches(':disabled') && uploadInput.matches(':disabled') && !description.disabled &&
        section.querySelector('[data-metadata-loading]').checkVisibility(), 'HTMX must show progress and prevent competing uploads without blocking text edits.');
      selectImage(new File(['not sent'], 'thumbnail.png', {type: 'image/png'}));
      assert(!form.dataset.uploading && !uploadInput.value, 'The editor must discard a file selection that arrives during thumbnail import.');
      set(description, 'New <b>description</b> while fetching.');
      release();
      await wait(() => feedback.textContent.includes('Your details changed') && !fetchButton.disabled);
      assert(!uploadButton.matches(':disabled') && !uploadInput.matches(':disabled'), 'Upload controls must be available after the fetch finishes.');
      assert(card.querySelector('.link-preview-description').textContent === description.value && !card.querySelector('b') &&
        section.querySelector('.link-preview-card') === card, 'Refresh must keep newer edits as text in the mounted card.');
      const staged = form.elements.link.value;
      await fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
      await refresh();
      const signIn = () => feedback.querySelector('[data-editor-feedback-sign-in]');
      await wait(signIn);
      assert(signIn().getAttribute('href') === '/login' && signIn().target === '_blank' && fetchButton.textContent === 'Retry preview',
        'An expired session must offer sign-in without leaving the editor.');
      assert(form.elements.link.value === staged, 'The signed-out response must preserve the entire draft link.');

      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = 8;
      canvas.getContext('2d').fillRect(0, 0, 8, 8);
      const file = new File([await new Promise(resolve => canvas.toBlob(resolve))], 'link-thumbnail.png', {type: 'image/png'});
      let uploadRequests = 0, filePickerOpens = 0;
      uploadInput.addEventListener('click', event => { event.preventDefault(); filePickerOpens++; });
      imageStatus.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        const image = ctx.request.body.get('image');
        assert([...ctx.request.body.keys()].join() === 'image' && image.name === file.name && image.size === file.size,
          'Upload and Retry must use HTMX and send only the selected file.');
        uploadRequests++;
      });
      selectImage(file);
      await wait(() => !form.dataset.uploading && imageStatus.querySelector('[data-upload-retry]'));
      assert(imageStatus.querySelector('a')?.target === '_blank' && form.elements.link.value === staged && !uploadInput.value,
        'A signed-out upload must offer recovery and preserve the staged card.');
      const login = await fetch(signIn().href, {method: 'POST', redirect: 'manual', body: new URLSearchParams({provider: 'email', email: 'trentnix@gmail.com', password: 'Sample-Password-123!'})});
      assert(login.type === 'opaqueredirect', 'Signing back in must succeed.');
      imageStatus.querySelector('[data-upload-retry]').click();
      assert(form.dataset.uploading && form.querySelector('[type="submit"]').disabled, 'Save must wait for the image.');
      await wait(() => !form.dataset.uploading && link().imageID !== importedImageID);
      assert(uploadRequests === 2 && filePickerOpens === 0 && thumbnail.checkVisibility() && showImage.checked,
        'Retry must use the retained file, show the new image, and avoid the file chooser.');
      assert(link().description === description.value && link().title === title && !imageStatus.querySelector('a'),
        'Replacing the image must keep the edited text and clear authentication feedback.');
      const removeImage = section.querySelector('[data-image-reset]');
      removeImage.focus();
      removeImage.click();
      assert(!link().imageID && !thumbnail.checkVisibility() && link().title === title, 'Removing the image must keep the card details.');
      assert(document.activeElement === section.querySelector('[data-media-browse]'), 'Removing the image must keep focus on the image controls.');
      section.querySelector('[data-media-browse]').click();
      await wait(() => document.querySelector('.media-browser [data-media-select]'));
      document.querySelector('.media-browser [data-media-select]').click();
      await wait(() => !document.querySelector('.media-browser') && link().imageID);
      assert(showImage.checked && thumbnail.checkVisibility() && link().description === description.value,
        'Choosing a library image must update only the image and its visibility.');
      showImage.click();
      const imageID = link().imageID;
      set(section.querySelector('#link-url'), 'http://example.test/bad-image');
      fetchButton.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        const send = ctx.fetch;
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          const headers = new Headers(response.headers);
          headers.set('Upload-Storage-Full', 'true');
          return new Response(response.body, {status: response.status, headers});
        };
      }, {once: true});
      await refresh();
      await wait(() => feedback.textContent.includes('existing image was kept'));
      const refreshed = JSON.parse(form.elements.link.value);
      assert(refreshed.title === 'Still usable' && refreshed.imageID === imageID && refreshed.hideImage && uploadButton.matches(':disabled'),
        'A failed thumbnail import must keep the existing image and its visibility setting. A full-storage response must disable uploads.');
      set(section.querySelector('#link-url'), 'http://example.test/article');
      fetchButton.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        assert(ctx.request.body.get('image') === 'false', 'Do not request a thumbnail when storage is full.');
      }, {once: true});
      await refresh();
      await wait(() => section.querySelector('#link-title').value === 'An interesting article');
      assert(JSON.parse(form.elements.link.value).imageID === imageID && JSON.parse(form.elements.link.value).hideImage && uploadButton.matches(':disabled'),
        'Metadata-only refresh must keep the existing image and must not re-enable uploads.');
      set(section.querySelector('#link-title'), title);
      set(description, 'A manually edited description.\nA second line remains readable.');
      const saved = form.elements.link.value;
      await removeTestComponent(section.querySelector('[data-component-remove]'));
      assert(section.hidden && section.querySelector('fieldset').disabled && !form.elements.link.value, 'Removing a link must clear its source and disable hidden required fields.');
      await undoTestComponent(form.querySelector('[data-component-undo="link-preview"]'));
      assert(form.elements.link.value === saved && section.querySelector('#link-title').value === title && !section.querySelector('input[type="checkbox"]').checked, 'Undo must restore the edited card and image preference.');
      form.querySelector('[data-component-picker] summary').click();
      setTestComponentSource(await addTestComponent(form.querySelector('[data-component-add="pdf-preview"]')), [{id: 'a'.repeat(64) + '.pdf', label: 'Example PDF', size: 200}]);
      await moveTestComponent(section, 'down');
      assert(form.elements.componentOrder.value === '["pdf-preview","link-preview"]', 'Links must use the shared component order.');
      await removeTestComponent(form.querySelector('[data-post-component="pdf-preview"] [data-component-remove]'));
      form.querySelector('[name="published"][value="on"]').checked = true;
      form.dispatchEvent(new Event('input', {bubbles: true}));
      await wait(() => Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.v1:') && localStorage.getItem(key).includes('thoughtfully')));
      sessionStorage.setItem('link-stage', 'recover'); location.reload(); return;
    }
    if (stage === 'recover') {
      await wait(() => document.querySelector('[data-draft-recovery]') && !document.querySelector('[data-draft-recovery]').hidden);
      document.querySelector('[data-draft-restore]').click();
      const form = document.querySelector('#post-form');
      await wait(() => form.querySelector('#link-title').value.includes('thoughtfully'));
      assert(!form.querySelector('[data-link-editor] input[type="checkbox"]').checked && JSON.parse(form.elements.link.value).imageID, 'Recovery must retain the hidden thumbnail and edited text.');
      sessionStorage.setItem('link-stage', 'view'); form.requestSubmit(); return;
    }
    if (stage === 'view') {
      await wait(() => document.querySelector('.post-body .link-preview-card'));
      const card = document.querySelector('.post-body .link-preview-card');
      assert(card.href === 'http://example.test/article' && card.getAttribute('hx-boost') === 'false', 'Reader links must use the saved destination outside HTMX.');
      assert(card.textContent.includes('thoughtfully') && card.textContent.includes('manually edited') && card.textContent.includes('example.test') && !card.querySelector('img'), 'The saved card must retain edits, show its real domain, and honor the image toggle.');
      assert(document.documentElement.scrollWidth <= innerWidth + 1, 'The card must fit narrow and wide viewports.');
      await htmx.ajax('GET', document.querySelector('a[href^="/post/update/"]').getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
      await wait(() => document.querySelector('#link-title'));
      const form = document.querySelector('#post-form');
      assert(form.querySelector('#link-title').value.includes('thoughtfully') && !form.querySelector('[data-link-editor] input[type="checkbox"]').checked, 'Reopening the editor must preserve the card.');
      form.querySelector('[data-link-editor] input[type="checkbox"]').click();
      const image = form.querySelector('.link-preview-card img');
      assert(!image.hidden && image.src.includes('/images/'), 'A retained thumbnail must be available when shown again.');
      const duplicate = await addTestComponent(form.querySelector('[data-component-add="link-preview"]'));
      const url = duplicate.querySelector('[data-link-field="url"]');
      assert(url.id !== 'link-url' && url.labels[0].contains(url) && document.activeElement === url, 'A second link must keep its own labeled and focused fields.');
      set(url, 'http://example.test/article');
      duplicate.querySelector('[data-link-fetch]').click();
      await wait(() => duplicate.querySelector('[data-link-field="title"]').value === 'An interesting article');
      assert(duplicate.querySelector('.link-preview-card').href === url.value && form.querySelector('#link-title').value === title,
        'Fetching a second card must leave the original untouched.');
      await report('PASS');
    }
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
