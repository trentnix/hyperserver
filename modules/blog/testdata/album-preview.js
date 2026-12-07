(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const photos = __PHOTOS__;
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
    let formSubmissions = 0;
    document.addEventListener('submit', event => { if (event.target.method !== 'dialog') { formSubmissions++; event.preventDefault(); } }, true);
    const source = list => list.map(photo => `![${photo.caption.replace(/[\\\[\]]/g, '\\$&')}](/images/${photo.id})`).join('\n');
    const form = document.querySelector('#post-form');
    const add = form.querySelector('[data-component-add=photo-album]');
    await wait(() => form.querySelector('.CodeMirror') && !add.closest('details').hidden);
    for (const list of [photos, [photos[0]]]) {
      const panel = await addTestComponent(add);
      setTestComponentSource(panel, source(list));
      await closeComponentSettings(form);
      assert(!panel.closest('dialog').open, 'Done must accept the unsaved album.');
    }
    const fields = () => JSON.stringify([...new FormData(form)].map(([key, value]) => [key, String(value)]));
    const savedFields = fields();
    form.querySelector('.tool-preview').click();
    const preview = form.querySelector('[data-writing-preview]');
    await wait(() => preview.querySelectorAll('.photo-album [data-htmx-powered]').length === 51);
    assert(fields() === savedFields, 'Rendered preview payloads must not join the enclosing post submission.');
    const albums = preview.querySelectorAll('.photo-album');
    assert(albums.length === 2, 'Independent component instances must render.');
    const reader = document.querySelector('#album-reader');
    const ready = count => reader.open && !reader.hasAttribute('aria-busy') && reader.querySelector('header p')?.textContent === count && reader.querySelector('[data-album-image]')?.naturalWidth && !reader.querySelector('.album-viewer-image-frame').hasAttribute('aria-busy');
    let submissions = 0;
    document.addEventListener('htmx:before:request', event => {
      const request = event.detail.ctx.request;
      if (!String(request.action).includes('/post/album-preview')) return;
      submissions++;
      assert([...request.body.keys()].join(',') === 'albumPreview', 'Preview requests must submit only the selected album: ' + [...request.body.keys()].join(','));
    });
    const last = albums[0].querySelectorAll('[data-album-photo]')[49];
    last.dataset.caption = 'The grid DOM is not the preview source.';
    last.focus();
    const scroll = scrollY;
    last.click();
    assert(reader.open, 'Clicking a photo must open the viewer without prompting to leave the editor.');
    await wait(() => ready('Photo 50 of 50'));
    assert(reader.querySelectorAll('[data-album-thumbnail]').length === 50, 'The server must render all thumbnails.');
    assert(reader.querySelector('.album-viewer-caption-text').textContent === photos[49].caption && !reader.querySelector('script'), 'Preview captions must round-trip as text.');
    if (reader.querySelector('nav').hidden) reader.querySelector('[data-album-thumbnails]').click();
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    const selected = reader.querySelector('[aria-current=true]').getBoundingClientRect();
    const strip = reader.querySelector('nav').getBoundingClientRect();
    assert(selected.left >= strip.left && selected.right <= strip.right, 'Large albums must scroll the selected thumbnail into view.');
    assert(reader.scrollWidth <= reader.clientWidth + 1 && reader.scrollHeight <= reader.clientHeight + 1, 'Large albums and long captions must fit the viewer.');
    reader.querySelector('[data-album-next]').click();
    await wait(() => ready('Photo 1 of 50'));
    reader.dispatchEvent(new KeyboardEvent('keydown', {key: 'End', bubbles: true, cancelable: true}));
    await wait(() => ready('Photo 50 of 50'));
    reader.close();
    await wait(() => !reader.querySelector('[data-album-image]'));
    assert(document.activeElement === last && scrollY === scroll, 'Closing must restore the preview link and scroll position.');
    albums[1].querySelector('[data-album-photo]').click();
    await wait(() => ready('Photo 1 of 1'));
    assert(reader.querySelector('nav').hidden && reader.querySelector('[data-album-next]').hidden, 'A second instance must not include photos from the first album.');
    reader.close();
    await wait(() => !reader.querySelector('[data-album-image]'));
    assert(submissions === 4, 'All preview navigation must use the server.');
    assert(formSubmissions === 0 && !document.querySelector('[aria-invalid=true]'), 'Previewing must not validate or submit the empty post form.');
    await fetch('/auth/logout', {method: 'POST', redirect: 'manual'});
    last.click();
    await wait(() => reader.open && reader.querySelector('[role=status]')?.textContent.includes('sign in again'));
    assert(!reader.querySelector('[data-album-selected]'), 'Expired sessions must show feedback without injecting an error page into the viewer.');
    reader.close();
    await report('PASS');
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
