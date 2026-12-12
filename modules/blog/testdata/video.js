(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const end = Date.now() + 12000;
    while (!predicate()) { if (Date.now() > end) throw new Error('Timed out: ' + predicate); await new Promise(resolve => setTimeout(resolve, 25)); }
  };
  const set = (input, value) => { input.value = value; input.dispatchEvent(new Event('input', {bubbles: true})); };
  const refresh = async (section, accept = true) => {
    const button = section.querySelector('[data-video-fetch]');
    button.click();
    const confirmation = () => document.querySelector('dialog[open] [data-confirm-' + (accept ? 'accept' : 'cancel') + ']');
    await wait(confirmation);
    if (accept) confirmation().click();
    else {
      const declined = new Promise(resolve => button.addEventListener('htmx:finally:request', resolve, {once: true}));
      confirmation().click();
      await declined;
    }
  };
  const holdRequest = (button, check) => {
    let release;
    button.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
      check?.(ctx.request);
      const send = ctx.fetch;
      ctx.fetch = async (...args) => {
        const response = await send(...args);
        await new Promise(resolve => { release = resolve; });
        return response;
      };
    }, {once: true});
    return () => release;
  };
  const holdFetch = button => holdRequest(button, request => {
    assert(request.body.toString() === new URLSearchParams({url: button.closest('fieldset').querySelector('[data-video-field="url"]').value}).toString(), 'Send only the video URL.');
  });
  const title = 'A video title that wraps across several lines on a narrow phone screen';
  const caption = 'A caption with <markup> and & characters.\nA second line stays with the video.';
  try {
    const stage = sessionStorage.getItem('video-stage');
    if (!stage) {
      await wait(() => document.querySelector('[data-video-editor] [name="video"]').hidden && document.querySelector('#post-form .CodeMirror'));
      const form = document.querySelector('#post-form');
      const section = form.querySelector('[data-video-editor]');
      const fetchButton = section.querySelector('[data-video-fetch]');
      assert(section.hidden && section.querySelector('fieldset').disabled, 'An unused video component must not block validation.');
      form.elements.title.value = 'Video component review'; form.elements.slug.value = 'video-component-review';
      form.querySelector('[data-component-picker] summary').click();
      const options = [...form.querySelectorAll('[data-component-add]:not([hidden])')];
      assert(options.every(button => Math.abs(button.getBoundingClientRect().height - options[0].getBoundingClientRect().height) < 1), 'Component picker entries must have equal heights.');
      await addTestComponent(form.querySelector('[data-component-add="video"]'));
      assert(!section.hidden && document.activeElement.id === 'video-url' && !section.querySelector('fieldset').disabled, 'Adding Video must focus its URL and enable its fields.');
      assert(!form.querySelector('#video-title').required, 'Video titles must be optional.');
      const componentHeight = section.getBoundingClientRect().height;
      set(form.querySelector('#video-url'), 'https://attacker.test/watch?v=M7lc1UVf-VE');
      fetchButton.click();
      await wait(() => section.querySelector('[data-video-status]').textContent.includes('YouTube or Vimeo'));
      set(form.querySelector('#video-url'), 'https://youtu.be/M7lc1UVf-VE?t=1m30s');
      const finishLoading = holdFetch(fetchButton);
      fetchButton.click();
      await wait(finishLoading);
      assert(fetchButton.disabled && !form.querySelector('#video-title').disabled && section.querySelector('[data-video-loading]').checkVisibility(), 'HTMX must disable Fetch, keep fields editable, and show progress.');
      assert(Math.abs(section.getBoundingClientRect().height - componentHeight) < 1, 'Fetching details must not resize the component.');
      finishLoading()();
      await wait(() => form.querySelector('#video-title').value === 'Source video title' && !fetchButton.disabled);
      assert(!fetchButton.disabled && !section.querySelector('[data-video-loading]').checkVisibility(), 'HTMX must restore the button and hide progress after fetching.');
      assert(Math.abs(section.getBoundingClientRect().height - componentHeight) < 1, 'The fetch confirmation must not resize the component.');
      assert(form.querySelector('#video-caption').value === 'Source video description.', 'Fetch details must copy the source description into the caption.');
      assert(section.querySelector('[data-video-status]').textContent === 'Video details fetched.' && !section.querySelector('[data-component-unsaved]').hidden, 'Fetched details must have a concise confirmation and remain marked unsaved.');
      set(form.querySelector('#video-title'), title);
      assert(!section.querySelector('[data-video-status]').textContent && !section.querySelector('[data-component-unsaved]').hidden, 'Editing the title must clear the fetch confirmation while retaining the unsaved indicator.');
      assert(Math.abs(section.getBoundingClientRect().height - componentHeight) < 1, 'Clearing the fetch confirmation must not resize the component.');
      set(form.querySelector('#video-caption'), caption);
      await refresh(section, false);
      assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'Canceling refresh must preserve author edits.');
      await refresh(section);
      await wait(() => form.querySelector('#video-title').value === 'Source video title');
      assert(form.querySelector('#video-caption').value === 'Source video description.', 'Confirmed refresh must replace available details.');
      set(form.querySelector('#video-caption'), caption);
      assert(!section.querySelector('[data-video-status]').textContent, 'Editing the caption must clear the fetch confirmation.');
      set(form.querySelector('#video-title'), title);
      set(form.querySelector('#video-url'), 'https://youtube.com/watch?v=ccccccccccc');
      await refresh(section);
      await wait(() => section.querySelector('[data-video-status] .form-error[role="alert"]'));
      assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'Failed fetching must preserve manual details.');
      set(form.querySelector('#video-url'), 'https://youtu.be/ddddddddddd');
      await refresh(section);
      await wait(() => form.querySelector('#video-title').value === 'Title only');
      assert(form.querySelector('#video-caption').value === caption && section.querySelector('[data-video-status]').textContent.includes('No description'), 'Missing source descriptions must preserve the author caption and explain the result.');
      set(form.querySelector('#video-url'), 'https://youtu.be/M7lc1UVf-VE?t=1m30s');
      const releaseDetails = holdFetch(fetchButton);
      await refresh(section);
      await wait(releaseDetails);
      set(form.querySelector('#video-title'), title);
      releaseDetails()();
      await wait(() => section.querySelector('[data-video-status]').textContent.includes('details changed'));
      assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'An in-flight response must not overwrite newer edits.');

      const staged = form.elements.video.value;
      const logout = await fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
      assert(logout.type === 'opaqueredirect', 'The session must be signed out before retrying.');
      await refresh(section);
      const signIn = () => section.querySelector('[data-editor-feedback-sign-in]');
      await wait(signIn);
      assert(signIn().getAttribute('href') === '/login' && signIn().target === '_blank' && fetchButton.textContent === 'Retry details', 'An expired session must offer sign-in without leaving the editor.');
      assert(form.elements.video.value === staged, 'The signed-out response must preserve all video fields.');
      const login = await fetch(signIn().href, {method: 'POST', redirect: 'manual', body: new URLSearchParams({provider: 'email', email: 'trentnix@gmail.com', password: 'Sample-Password-123!'})});
      assert(login.type === 'opaqueredirect', 'Signing back in must succeed.');
      await refresh(section);
      await wait(() => form.querySelector('#video-title').value === 'Source video title');
      assert(form.querySelector('#video-caption').value === 'Source video description.' && form.elements.title.value === 'Video component review', 'Retry must fill the video details and preserve the rest of the post.');
      set(form.querySelector('#video-title'), title);
      set(form.querySelector('#video-caption'), caption);

      const dialog = section.closest('dialog');
      const done = dialog.querySelector('[data-component-done]');
      for (const videoFirst of [true, false]) {
        const releaseVideo = holdFetch(fetchButton);
        await refresh(section);
        await wait(releaseVideo);
        const videoFinished = new Promise(resolve => fetchButton.addEventListener('htmx:finally:request', resolve, {once: true}));
        const releaseDone = holdRequest(done);
        done.click();
        await wait(releaseDone);
        if (videoFirst) {
          releaseVideo()();
          await videoFinished;
          assert(dialog.open && !section.querySelector('[data-metadata-result]'), 'A canceled lookup must not swap into the editor while Done is pending.');
          await wait(() => !fetchButton.disabled);
          fetchButton.click();
          assert(!document.querySelector('.editor-confirmation[open]'), 'Retry must not open a replacement prompt while Done is pending.');
        }
        releaseDone()();
        await wait(() => !done.hasAttribute('aria-busy'));
        assert(!dialog.open, 'One click on Done must apply manual settings without waiting for the lookup.');
        if (!videoFirst) {
          releaseVideo()();
          await videoFinished;
        }
        form.querySelector('[data-component-row="video"] [data-component-edit]').click();
        assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'Neither response order may let the canceled lookup overwrite the manual settings.');
      }

      set(form.querySelector('#video-url'), 'https://attacker.test/watch?v=M7lc1UVf-VE');
      form.requestSubmit();
      await wait(() => form.querySelector('#editor-errors').textContent.includes('YouTube or Vimeo'));
      assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'Validation must preserve video details.');
      set(form.querySelector('#video-url'), 'https://youtu.be/M7lc1UVf-VE?t=1m30s');
      const saved = form.elements.video.value;
      await removeTestComponent(section.querySelector('[data-component-remove]'));
      assert(section.hidden && section.querySelector('fieldset').disabled && !form.elements.video.value, 'Removing Video must clear and disable its fields.');
      await undoTestComponent(form.querySelector('[data-component-undo="video"]'));
      assert(form.elements.video.value === saved && form.querySelector('#video-title').value === title, 'Undo must restore the unsaved video.');
      form.querySelector('[data-component-picker] summary').click();
      setTestComponentSource(await addTestComponent(form.querySelector('[data-component-add="link-preview"]')), {url: 'https://example.test/', title: 'Example link'});
      await moveTestComponent(section, 'down');
      assert(form.elements.componentOrder.value === '["link-preview","video"]', 'Video must use the shared component ordering.');
      await removeTestComponent(form.querySelector('[data-post-component="link-preview"] [data-component-remove]'));
      assert(!form.elements.content.required, 'A video-only post must be allowed.');
      form.querySelector('[name="published"][value="on"]').checked = true;
      form.dispatchEvent(new Event('input', {bubbles: true}));
      await wait(() => Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.v1:') && localStorage.getItem(key).includes('M7lc1UVf-VE')));
      sessionStorage.setItem('video-stage', 'recover'); location.reload(); return;
    }
    if (stage === 'recover') {
      await wait(() => document.querySelector('[data-draft-recovery]') && !document.querySelector('[data-draft-recovery]').hidden);
      document.querySelector('[data-draft-restore]').click();
      const form = document.querySelector('#post-form');
      await wait(() => form.querySelector('#video-title').value === title);
      assert(form.querySelector('#video-caption').value === caption && form.elements.componentOrder.value === '["video"]', 'Recovery must retain video details and order.');
      sessionStorage.setItem('video-stage', 'youtube'); form.requestSubmit(); return;
    }
    await wait(() => document.querySelector('.post-body .video-component iframe'));
    const video = document.querySelector('.post-body .video-component');
    assert(video.textContent.includes(caption) && !video.querySelector('markup'), 'The video caption must be safely rendered.');
    const expectedTitle = stage === 'youtube' ? title : 'Vimeo video';
    assert(stage === 'youtube' ? video.querySelector('h3')?.textContent === title : !video.querySelector('h3'), 'An optional title must render only when provided.');
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Video components must fit all tested viewports.');
    const frame = video.querySelector('iframe');
    assert(frame && frame.title === expectedTitle && frame.referrerPolicy === 'strict-origin' && frame.allow.includes('fullscreen') && !frame.hasAttribute('allowfullscreen') && !frame.allow.includes('autoplay'), 'Player controls, accessible title, fullscreen, and origin-only referrer policy must be set without duplicate fullscreen or autoplay permissions.');
    assert(frame.loading === 'lazy' && !video.querySelector('button') && new URL(frame.src).searchParams.get('autoplay') === '0', 'The provider preview must appear without an extra click and wait for Play.');
    assert(frame.getBoundingClientRect().height >= 200, 'The player must remain usable on narrow screens.');
    if (stage === 'youtube') {
      assert(frame.src === 'https://www.youtube-nocookie.com/embed/M7lc1UVf-VE?autoplay=0&playsinline=1&start=90', 'YouTube must use its validated ID and requested start time.');
      assert(!video.querySelector('a'), 'The player must not have a redundant external viewing link.');
      await htmx.ajax('GET', document.querySelector('a[href^="/post/update/"]').getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
      await wait(() => document.querySelector('#video-title'));
      const form = document.querySelector('#post-form');
      assert(form.querySelector('#video-title').value === title && form.querySelector('#video-caption').value === caption, 'Reopening the editor must preserve video fields.');
      form.querySelector('[data-component-row="video"] [data-component-edit]').click();
      set(form.querySelector('#video-url'), 'https://vimeo.com/123456789/5e2d1c1e6d#t=45s');
      await refresh(form.querySelector('[data-video-editor]'));
      await wait(() => form.querySelector('#video-title').value === 'Source Vimeo title');
      assert(form.querySelector('#video-caption').value === 'Source Vimeo description.', 'Vimeo details must be fetched with the unlisted URL.');
      set(form.querySelector('#video-url'), 'https://vimeo.com/123456789/5e2d1c1e6d#t=46s');
      assert(!form.querySelector('[data-video-status]').textContent, 'Editing the URL must clear the fetch confirmation.');
      set(form.querySelector('#video-url'), 'https://vimeo.com/123456789/5e2d1c1e6d#t=45s');
      set(form.querySelector('#video-caption'), caption);
      set(form.querySelector('#video-title'), '');
      sessionStorage.setItem('video-stage', 'vimeo'); form.requestSubmit(); return;
    }
    assert(frame.src === 'https://player.vimeo.com/video/123456789?h=5e2d1c1e6d&autoplay=0&dnt=1#t=45s', 'Vimeo must retain its unlisted hash and timestamp.');
    assert(!video.querySelector('a'), 'Vimeo must not have a redundant external viewing link.');
    await report('PASS');
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
