(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const deadline = Date.now() + 12000;
    while (!predicate()) {
      if (Date.now() > deadline) throw new Error('Timed out: ' + predicate);
      await new Promise(resolve => setTimeout(resolve, 25));
    }
  };
  window.addEventListener('error', event => report('Browser error: ' + event.message));
  try {
    let unrelatedError = false;
    const observeError = () => { unrelatedError = true; };
    document.addEventListener('htmx:error', observeError);
    document.body.dispatchEvent(new CustomEvent('htmx:error', {bubbles: true, detail: {}}));
    document.removeEventListener('htmx:error', observeError);
    assert(unrelatedError, 'The album reader must not suppress unrelated HTMX errors.');
    const links = [...document.querySelectorAll('[data-album-photo]')];
    const reader = document.querySelector('#album-reader');
    const loaded = number => reader.open && !reader.hasAttribute('aria-busy') && reader.querySelector('header p')?.textContent === `Photo ${number} of 3` && reader.querySelector('[data-album-image]')?.naturalWidth && !reader.querySelector('.album-viewer-image-frame').hasAttribute('aria-busy');
    let requests = 0, latestRequest;
    document.addEventListener('htmx:before:request', event => {
      if (String(event.detail.ctx.request.action).includes('album=')) {
        requests++;
        latestRequest = event.detail.ctx.request;
      }
    });
    assert(links.length === 3 && links.every(link => link.hasAttribute('hx-get')), 'Saved albums must expose HTMX navigation.');
    links[1].focus();
    const scroll = scrollY;
    links[1].click();
    await wait(() => loaded(2));
    assert(reader.matches(':modal') && reader.contains(document.activeElement), 'The reader must trap focus.');
    const toolbar = reader.querySelector('.album-viewer-tools');
    const captionButton = reader.querySelector('[data-album-captions]');
    assert(reader.querySelector('.album-viewer-caption-text').textContent === 'Second <script>plain text</script>' && !reader.querySelector('script'), 'The server must escape captions.');
    // The page can show an older album than the server. Navigation must use the
    // returned fragment, not the photo count from the original grid.
    links[2].remove();
    const next = reader.querySelector('[data-album-next]');
    next.focus();
    next.click();
    await wait(() => loaded(3));
    assert(document.activeElement.id === 'album-next', 'Navigation must preserve keyboard focus.');
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'Home', bubbles: true, cancelable: true}));
    await wait(() => loaded(1));
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'End', bubbles: true, cancelable: true}));
    await wait(() => loaded(3));
    links[1].after(links[2]);
    reader.querySelector('[data-album-next]').click();
    await wait(() => loaded(1));
    reader.querySelector('[data-album-prev]').click();
    await wait(() => loaded(3));
    reader.querySelector('[data-album-captions]').click();
    reader.querySelector('[data-album-captions]').focus();
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'Home', bubbles: true, cancelable: true}));
    await wait(() => loaded(1));
    assert(document.activeElement === reader.querySelector('[data-album-captions]'), 'Keyboard navigation from the caption toggle must preserve focus on that control.');
    assert(reader.querySelector('.album-viewer-tools') === toolbar && reader.querySelector('[data-album-captions]') === captionButton, 'Photo navigation must keep the toolbar and its controls mounted.');
    assert(reader.querySelector('figcaption').hidden, 'Caption visibility must survive a fragment swap.');
    reader.querySelector('[data-album-captions]').click();
    assert(!reader.querySelector('figcaption').hidden, 'A persistent toolbar must handle each click once after repeated swaps.');
    if (reader.querySelector('nav').hidden) reader.querySelector('[data-album-thumbnails]').click();
    reader.querySelector('#album-thumbnail-2').focus();
    reader.querySelector('#album-thumbnail-2').click();
    await wait(() => loaded(2));
    reader.querySelector('#album-thumbnail-2').dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowRight', bubbles: true, cancelable: true}));
    await wait(() => loaded(3));
    assert(document.activeElement.id === 'album-thumbnail-3', 'Thumbnail keyboard selection must move focus.');
    reader.querySelector('[data-album-zoom]').click();
    assert(reader.querySelector('.album-zoomed'), 'Zoom must remain browser-local.');
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}));
    assert(reader.open && !reader.querySelector('.album-zoomed'), 'Escape must reset zoom before closing.');
    assert(requests >= 6, 'Photo navigation must request server-rendered HTML.');

    document.addEventListener('htmx:before:swap', event => {
      for (const task of event.detail.tasks) {
        const image = task.fragment.querySelector('[data-album-image]');
        if (image) image.src = '/test/album-retry-image';
      }
    }, {once: true});
    reader.querySelector('[data-album-next]').click();
    await wait(() => reader.querySelector('[data-album-retry]:not([hidden])'));
    reader.querySelector('[data-album-retry]').click();
    await wait(() => reader.querySelector('[role=status]').textContent === 'Loading photo…');
    assert(reader.querySelector('.album-viewer-image-frame').hasAttribute('aria-busy') && reader.querySelector('[data-album-zoom]').disabled, 'Slow retries must announce loading and keep zoom disabled.');
    await wait(() => loaded(1));
    assert(!reader.querySelector('[role=status]').textContent && reader.querySelector('[data-album-retry]').hidden, 'A successful retry must clear its loading feedback and hide the template retry control.');

    // A new image can still be loading when the fragment is ready. The zoom
    // control is then disabled, so keyboard focus needs a usable fallback.
    document.addEventListener('htmx:before:swap', event => {
      for (const task of event.detail.tasks) {
        const image = task.fragment.querySelector('[data-album-image]');
        if (image) image.src = '/test/image.svg?size=wide&slow=1';
      }
    }, {once: true});
    reader.querySelector('[data-album-zoom]').focus();
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'Home', bubbles: true, cancelable: true}));
    await wait(() => !reader.hasAttribute('aria-busy') && reader.querySelector('header p')?.textContent === 'Photo 1 of 3');
    assert(reader.querySelector('[data-album-zoom]').disabled && document.activeElement === reader.querySelector('.album-viewer-image-frame'), 'Focus must fall back to the photo frame when the previous control is disabled.');
    await wait(() => loaded(1));
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'End', bubbles: true, cancelable: true}));
    await wait(() => loaded(3));

    const delayed = reader.querySelector('[data-album-next]');
    const original = delayed.getAttribute('hx-get');
    delayed.setAttribute('hx-get', '/test/album-delayed?' + original.split('?')[1]);
    htmx.process(delayed);
    delayed.click();
    await wait(() => reader.hasAttribute('aria-busy'));
    assert(reader.querySelector('header p').textContent === 'Photo 3 of 3', 'Pending HTML must retain the displayed photo.');
    reader.querySelector('[data-album-image]').dispatchEvent(new Event('load'));
    assert(reader.querySelector('.album-viewer-image-frame').hasAttribute('aria-busy'), 'A late image load must not clear the busy state of newer navigation.');
    reader.querySelector('[data-album-image]').dispatchEvent(new Event('error'));
    assert(reader.querySelector('.album-viewer-image-frame').hasAttribute('aria-busy'), 'A late image error must not clear the busy state of newer navigation.');
    await wait(() => loaded(1));

    reader.querySelector('[data-album-next]').click();
    await wait(() => reader.hasAttribute('aria-busy'));
    const replacedRequest = latestRequest;
    const winner = reader.querySelector('[data-album-prev]');
    winner.setAttribute('hx-get', links[2].getAttribute('hx-get'));
    htmx.process(winner);
    winner.click();
    await wait(() => loaded(3));
    assert(replacedRequest.signal.aborted, 'A newer navigation must abort the superseded request.');
    await new Promise(resolve => setTimeout(resolve, 900));
    assert(loaded(3), 'A superseded response must not change the selected photo.');
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'Home', bubbles: true, cancelable: true}));
    await wait(() => loaded(1));

    const fail = reader.querySelector('[data-album-next]');
    fail.setAttribute('hx-get', '/test/album-error');
    htmx.process(fail);
    fail.click();
    await wait(() => reader.querySelector('[role=status]').textContent.includes('no longer available'));
    assert(reader.querySelector('header p').textContent === 'Photo 1 of 3', 'A failed response must not replace the viewer with an error page.');
    const failedMessage = reader.querySelector('[role=status]').textContent;
    reader.querySelector('[data-album-image]').dispatchEvent(new Event('load'));
    assert(reader.querySelector('[role=status]').textContent === failedMessage, 'A late image load must not erase a newer navigation error.');
    reader.querySelector('[data-album-image]').dispatchEvent(new Event('error'));
    assert(reader.querySelector('[role=status]').textContent === failedMessage, 'A late image failure must not overwrite a newer navigation error.');
    reader.querySelector('[data-album-close]').click();
    await wait(() => !reader.open);
    assert(document.activeElement === links[1] && scrollY === scroll, 'Closing must restore focus and scroll.');

    const originalOpen = links[0].getAttribute('hx-get');
    links[0].setAttribute('hx-get', '/test/album-delayed?' + originalOpen.split('?')[1]);
    htmx.process(links[0]);
    links[0].click();
    await wait(() => reader.open && reader.hasAttribute('aria-busy'));
    assert([...reader.querySelectorAll('button:not([data-album-close])')].every(button => button.disabled), 'Photo controls must stay disabled until the opening request succeeds.');
    const pendingRequest = latestRequest;
    reader.querySelector('[data-album-close]').click();
    await wait(() => !reader.classList.contains('album-viewer'));
    assert(pendingRequest.signal.aborted, 'Closing must abort the pending HTMX request, not just ignore its response.');
    await new Promise(resolve => setTimeout(resolve, 900));
    assert(!reader.open && !reader.querySelector('[data-album-selected]'), 'A late response must not reopen a closed viewer.');
    links[0].setAttribute('hx-get', originalOpen);
    htmx.process(links[0]);
    document.addEventListener('htmx:before:request', event => {
      event.detail.ctx.fetch = () => Promise.reject(new TypeError('Test connection failure'));
    }, {once: true});
    links[0].click();
    await wait(() => reader.querySelector('[role=status]')?.textContent.includes('Close the viewer and try again'));
    assert(!document.querySelector('[data-request-error]'), 'An album connection failure must use the viewer feedback, not a second generic error.');
    reader.querySelector('[data-album-close]').click();
    await wait(() => !reader.classList.contains('album-viewer'));
    links[0].click();
    await wait(() => loaded(1));
    await htmx.ajax('GET', '/posts', {target: '#article-content', swap: 'innerHTML'});
    await wait(() => !reader.open);
    await report('PASS');
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
