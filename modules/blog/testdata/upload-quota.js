(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', resolve, {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const visible = node => node?.getBoundingClientRect().height > 0;
  const noticeVisible = root => {
    const notice = root.querySelector('.upload-storage-notice');
    if (!visible(notice)) return false;
    const style = getComputedStyle(notice);
    return style.color === 'rgb(161, 38, 38)' && style.backgroundColor === 'rgb(255, 243, 242)' && style.borderLeftWidth === '4px';
  };
  try {
    const form = document.querySelector(':is(#post-form, #page-form, #profile-form)');
    const fill = new URLSearchParams(location.search).get('fill');
    if (fill === 'image') {
      const [portrait, favicon] = form.querySelectorAll('[data-image-picker]');
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = 8;
      canvas.getContext('2d').fillRect(0, 0, 8, 8);
      const image = new File([await new Promise(resolve => canvas.toBlob(resolve))], 'image.png', {type: 'image/png'});
      async function upload(picker) {
        const files = new DataTransfer();
        files.items.add(image);
        const input = picker.querySelector('input[type="file"]');
        input.files = files.files;
        input.dispatchEvent(new Event('change', {bubbles: true}));
        await waitForComponent(() => !form.dataset.uploading && picker.querySelector('.upload-error'), 'image upload error');
      }
      await upload(portrait);
      assert(portrait.querySelector('.upload-error').textContent.includes('Upload storage has') && !form.hasAttribute('data-upload-storage-full'),
        'An image that does not fit must not block smaller uploads.');
      const originalFetch = window.fetch;
      window.fetch = (...args) => args[0] === '/post/images/upload' ? Promise.reject(new Error('Connection lost')) : originalFetch(...args);
      await upload(portrait);
      window.fetch = originalFetch;
      assert(portrait.querySelector('[data-upload-retry]'), 'A lost image request should offer Retry while storage is available.');
      const body = new FormData();
      body.append('file', new File(['x'], 'exact-fit.txt', {type: 'text/plain'}));
      const filled = await fetch('/post/files/upload', {method: 'POST', body});
      assert(filled.ok && filled.headers.get('Upload-Storage-Full') === 'true', 'An upload outside this editor must fill the remaining space.');
      await upload(favicon);
      assert(favicon.querySelector('.upload-error').textContent.includes('Upload storage has') && !portrait.querySelector('[data-upload-retry]'),
        'A full response must explain the failure and remove stale Retry actions from the other picker.');
    }
    if (fill === 'pdf') {
      const panel = await addTestComponent(form.querySelector('[data-component-add="pdf-preview"]'));
      const input = panel.querySelector('[data-download-files]');
      const transfer = new DataTransfer();
      transfer.items.add(new File(['%PDF-1.4\n% Exact fit\n%%EOF'], 'exact-fit.pdf', {type: 'application/pdf'}));
      input.files = transfer.files;
      input.dispatchEvent(new Event('change', {bubbles: true}));
      await waitForComponent(() => form.hasAttribute('data-upload-storage-full') && !form.dataset.uploading, 'storage filled by HTMX PDF upload');
      assert(panel.querySelector('[data-download-name]').value === 'exact-fit.pdf' && input.disabled &&
        panel.querySelector('[data-download-upload]').disabled && !panel.querySelector('[data-download-browse]').disabled &&
        !panel.querySelector('[data-upload-retry]'), 'An exact-fit PDF must apply and disable only further uploads.');
      form.querySelector('[data-component-cancel]').click();
      await waitForComponent(() => !form.querySelector('.component-dialog[open]'), 'closed PDF settings');
    }
    if (fill === '1') {
      await waitForComponent(() => form.querySelector('.tool-image'), 'Markdown toolbar');
      const panel = await addTestComponent(form.querySelector('[data-component-add="file-downloads"]'));
      const input = panel.querySelector('input[type="file"]');
      assert(!input.disabled && !form.hasAttribute('data-upload-storage-full'), 'There must be room to upload when the editor opens.');
      const selected = new DataTransfer();
      selected.items.add(new File(['fit'], 'exact-fit.txt', {type: 'text/plain'}));
      selected.items.add(new File(['skip'], 'next.txt', {type: 'text/plain'}));
      const fetchOriginal = window.fetch;
      let requests = 0;
      window.fetch = (path, options) => {
        if (path === '/post/files/upload') requests++;
        return fetchOriginal(path, options);
      };
      input.files = selected.files;
      input.dispatchEvent(new Event('change', {bubbles: true}));
      await waitForComponent(() => form.hasAttribute('data-upload-storage-full') && !form.dataset.uploading, 'storage filled by upload');
      window.fetch = fetchOriginal;
      const entries = JSON.parse(panel.querySelector('textarea[name]').value);
      assert(entries.length === 1 && entries[0].label === 'exact-fit.txt' && requests === 1, 'Keep the successful file and stop the batch when storage fills.');
      assert(input.disabled && panel.querySelector('[data-download-upload]').disabled && !panel.querySelector('[data-download-browse]').disabled &&
        noticeVisible(panel), 'A full response must update the open component without blocking the library.');
      form.querySelector('[data-component-cancel]').click();
      await waitForComponent(() => !form.querySelector('.component-dialog[open]'), 'closed settings');
    }
    assert(form.hasAttribute('data-upload-storage-full'), 'The editor must receive the full storage state.');
    for (const picker of form.querySelectorAll('.image-picker[data-image-picker]')) {
      assert(picker.querySelector('[data-image-upload]').disabled && picker.querySelector('input[type="file"]').disabled, 'Image upload controls must be disabled.');
      assert(!picker.querySelector('[data-media-browse]').disabled, 'Browsing existing images must stay available.');
    }
    assert(noticeVisible(form) && !form.querySelector('button[type="submit"]').disabled, 'The notice must be visible and saving must stay available.');
    if (form.id === 'profile-form') {
      assert(form.querySelector('#profile-image-help').previousElementSibling.matches('.upload-storage-notice'), 'The profile quota warning must come before image help.');
      await report('PASS'); return;
    }

    const previewControls = form.querySelector('.preview-image-controls .image-upload-controls');
    assert(previewControls.nextElementSibling.matches('.upload-storage-notice'), 'The preview image quota warning must sit directly below the buttons.');
    assert(form.querySelector('#markdown-help').previousElementSibling.matches('.upload-storage-notice'), 'The quota warning must come before Markdown help.');

    await waitForComponent(() => form.querySelector('.tool-image'), 'Markdown toolbar');
    assert(form.querySelector('.tool-image').disabled && form.querySelector('.imageInput').disabled && !form.querySelector('.tool-library').disabled,
      'The Markdown toolbar must disable uploading and keep the library available.');
    const kinds = form.id === 'post-form' ? ['pdf-preview', 'file-downloads', 'audio', 'photo-album', 'image-comparison', 'event', 'social-post', 'link-preview'] : ['pdf-preview'];
    for (const kind of kinds) {
      const panel = await addTestComponent(form.querySelector(`[data-component-add="${kind}"]`));
      assert(noticeVisible(panel), `${kind} must explain why uploads are paused.`);
      const inputs = [...panel.querySelectorAll('input[type="file"]')];
      assert(inputs.length && inputs.every(input => input.disabled), `${kind} file inputs must be disabled.`);
      const uploads = [...panel.querySelectorAll('button')].filter(button => /^Upload/.test(button.textContent.trim()));
      assert(uploads.length && uploads.every(button => button.disabled), `${kind} upload buttons must be disabled.`);
      const library = [...panel.querySelectorAll('button')].find(button => /^(Library|Choose image)$/.test(button.textContent.trim()));
      assert(library && !library.disabled, `${kind} must still allow browsing the library.`);
      if (kind === 'pdf-preview') {
        assert(panel.querySelector('.downloads-limits').previousElementSibling.matches('.upload-storage-notice'), 'The PDF quota warning must come before upload limits.');
        library.click();
        await waitForComponent(() => document.querySelector('.download-library input[type="radio"]'), 'existing PDF');
        document.querySelector('.download-library input[type="radio"]').click();
        document.querySelector('.download-library .form-actions button:last-child').click();
        await waitForComponent(() => panel.querySelector('[data-pdf-document] a[href]'), 'selected PDF');
      }
      if (kind === 'audio') {
        assert(panel.querySelector('.audio-file-actions').nextElementSibling.matches('.upload-storage-notice'), 'The audio quota warning must sit directly below the buttons.');
      }
      if (kind === 'link-preview') {
        let metadataOnly;
        const button = panel.querySelector('[data-link-fetch]');
        button.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
          metadataOnly = ctx.request.body.get('image') === 'false';
        }, {once: true});
        const url = panel.querySelector('input[type="url"]');
        url.value = 'http://example.test/article';
        url.dispatchEvent(new Event('input', {bubbles: true}));
        button.click();
        await waitForComponent(() => panel.querySelector('[data-metadata-status]').textContent.includes('Preview ready'), 'link preview details');
        const preview = JSON.parse(panel.querySelector('textarea[name="link"]').value);
        assert(metadataOnly && preview.title === 'An interesting article' && !preview.imageID, 'Link previews must fetch text details without importing an image.');
      }
      form.querySelector('[data-component-cancel]').click();
      await waitForComponent(() => !form.querySelector('.component-dialog[open]'), 'closed settings');
    }
    await report('PASS');
  } catch (error) { await report(error.message + '\n' + error.stack); }
})();
