(async () => {
  const errors = [];
  window.addEventListener('error', event => errors.push(event.message));
  window.addEventListener('unhandledrejection', event => errors.push(String(event.reason)));
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const visible = control => Boolean(control?.getClientRects().length);
  const set = (field, value) => { field.value = value; field.dispatchEvent(new Event('input', {bubbles: true})); };
  try {
    if (sessionStorage.getItem('without-htmx-save')) {
      assert(document.querySelector('.post-heading h1')?.textContent === 'Editor without HTMX', 'The native save must persist the draft.');
      assert(document.querySelector('.web-embed')?.textContent.includes('Native embed'), 'The native save must preserve the embed.');
      assert(document.querySelector('.video-component h3')?.textContent === 'Native video', 'The native save must preserve manually entered video details.');
      assert(document.querySelector('.link-preview-title')?.textContent === 'Native link', 'The native save must preserve manually entered link details.');
      assert(document.querySelector('.link-preview-card img')?.getAttribute('src')?.startsWith('/images/'), 'The native save must preserve the uploaded link image.');
      assert(document.querySelector('.post-body .pdf-preview'), 'The native save must preserve the uploaded PDF.');
      await report('PASS');
      return;
    }

    const form = document.querySelector('#post-form');
    await waitForComponent(() => form.querySelector('.CodeMirror') && visible(form.querySelector('.editor-htmx-notice')), 'editor and fallback notice');
    assert(!window.htmx && !visible(form.querySelector('.tool-preview')) && !visible(form.querySelector('.tool-library')), 'The writing toolbar must hide unavailable previews and library browsing.');
    assert(visible(form.querySelector('[data-image-upload]')) && !visible(form.querySelector('[data-media-browse]')), 'Image uploads must stay available without library browsing.');
    const preview = form.querySelector('[data-image-picker]');
    const image = document.createElement('canvas');
    image.width = image.height = 8;
    image.getContext('2d').fillRect(0, 0, 8, 8);
    const images = new DataTransfer();
    images.items.add(new File([await new Promise(resolve => image.toBlob(resolve))], 'Preview.png', {type: 'image/png'}));
    const imageInput = preview.querySelector('input[type="file"]');
    imageInput.files = images.files;
    imageInput.dispatchEvent(new Event('change', {bubbles: true}));
    await waitForComponent(() => form.elements.previewImage.value.endsWith('.png') && !form.dataset.uploading, 'preview image without HTMX');
    const series = form.querySelector('[data-series-panel] details');
    series.open = true;
    assert(!visible(series.querySelector('[data-series-find]')), 'Series search must be hidden without HTMX.');

    const add = type => addTestComponent(form.querySelector('[data-component-add="' + type + '"]'));
    const embed = await add('embed');
    assert(!visible(embed.querySelector('[data-embed-preview-button]')), 'Embed must hide its unavailable preview button.');
    assert(visible(embed.closest('dialog').querySelector('.editor-htmx-notice')), 'The fallback notice must be visible inside settings.');
    set(embed.querySelector('#embed-url'), 'https://widgets.example.test/demo');
    set(embed.querySelector('#embed-title'), 'Native embed');
    await closeComponentSettings(form);
    assert(componentRowIn(form, 'embed'), 'Embed settings must still apply locally.');

    const video = await add('video');
    assert(!visible(video.querySelector('[data-video-fetch]')), 'Video must hide its unavailable fetch button.');
    const source = video.querySelector('textarea[name="video"]');
    const sourceError = video.querySelector('[data-video-source-error]');
    source.value = '{';
    source.dispatchEvent(new Event('change', {bubbles: true}));
    assert(visible(source) && visible(sourceError), 'The invalid Video source and its explanation must remain visible without HTMX.');
    source.value = '';
    source.dispatchEvent(new Event('change', {bubbles: true}));
    assert(!visible(source) && !visible(sourceError), 'Correcting the source must restore the Video controls and clear the error.');
    set(video.querySelector('#video-url'), 'https://youtu.be/M7lc1UVf-VE');
    set(video.querySelector('#video-title'), 'Native video');
    await closeComponentSettings(form);
    assert(componentRowIn(form, 'video'), 'Video settings must still apply locally.');

    const link = await add('link-preview');
    assert(!visible(link.querySelector('[data-link-fetch]')), 'Link Preview must hide its unavailable fetch button.');
    const linkSource = link.querySelector('textarea[name="link"]');
    linkSource.value = '{';
    linkSource.dispatchEvent(new Event('change', {bubbles: true}));
    assert(visible(linkSource) && visible(link.querySelector('[data-link-source-error]')) && !visible(link.querySelector('[data-image-upload]')),
      'Invalid Link Preview source must show its own error and hide its image controls.');
    linkSource.value = '';
    linkSource.dispatchEvent(new Event('change', {bubbles: true}));
    assert(!visible(link.querySelector('[data-link-source-error]')), 'Correcting the source must clear its error.');
    set(link.querySelector('#link-url'), 'https://example.test/article');
    set(link.querySelector('#link-title'), 'Native link');
    assert(!visible(link.querySelector('[data-media-browse]')) && visible(link.querySelector('[data-image-upload]')),
      'Without HTMX, Link Preview must hide library browsing and keep its upload button.');
    const linkImage = link.querySelector('input[type="file"]');
    linkImage.files = images.files;
    linkImage.dispatchEvent(new Event('change', {bubbles: true}));
    await waitForComponent(() => link.querySelector('.link-preview-card img').getAttribute('src')?.startsWith('/images/') &&
      !form.dataset.uploading, 'link image without HTMX');
    await closeComponentSettings(form);
    assert(componentRowIn(form, 'link-preview'), 'Link settings must still apply locally.');

    const pdf = await add('pdf-preview');
    assert(visible(pdf.querySelector('[data-download-upload]')) && !visible(pdf.querySelector('[data-download-browse]')), 'Without HTMX, PDF upload must remain available while library browsing is hidden.');
    const files = new DataTransfer();
    files.items.add(new File(['%PDF-1.4\n%%EOF'], 'Native upload.pdf', {type: 'application/pdf'}));
    const input = pdf.querySelector('[data-download-files]');
    input.files = files.files;
    input.dispatchEvent(new Event('change', {bubbles: true}));
    await waitForComponent(() => pdf.querySelector('[data-download-name]')?.value === 'Native upload.pdf' && !form.dataset.uploading, 'native PDF upload');
    await closeComponentSettings(form);

    const social = await add('social-post');
    const url = social.querySelector('[data-social-post-field="url"]');
    url.focus();
    set(url, 'https://www.reddit.com/r/golang/comments/1abcde/golang/');
    url.blur();
    assert(!visible(social.querySelector('[data-social-post-live-preview]')), 'Social preview must stay closed without HTMX.');
    await closeComponentSettings(form);

    for (const [kind, selector] of [['related-posts', '[data-post-picker-search]'], ['file-downloads', '[data-download-browse]'], ['audio', '[data-audio-browse]']]) {
      const panel = await add(kind);
      assert(!visible(panel.querySelector(selector)), kind + ' must hide its unavailable picker.');
      panel.closest('dialog').querySelector('[data-component-cancel]').click();
    }
    assert(errors.length === 0, 'The editor must not raise errors when HTMX is missing: ' + errors.join(', '));
    set(form.elements.title, 'Editor without HTMX');
    form.querySelector('.CodeMirror').CodeMirror.setValue('Keep this text.');
    sessionStorage.setItem('without-htmx-save', '1');
    form.requestSubmit();
  } catch (error) { await report(String(error) + '\n' + error.stack); }
})();
