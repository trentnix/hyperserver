(async () => {
  await new Promise(resolve => document.addEventListener('DOMContentLoaded', () => setTimeout(resolve, 0), {once: true}));
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (value, message) => { if (!value) throw new Error(message); };
  const wait = async predicate => {
    const end = Date.now() + 12000;
    while (!predicate()) { if (Date.now() > end) throw new Error('Timed out: ' + predicate); await new Promise(resolve => setTimeout(resolve, 25)); }
  };
  const set = (field, value) => { field.value = value; field.dispatchEvent(new Event('input', {bubbles: true})); };
  const title = 'A recording title that wraps on a narrow mobile screen';
  const description = 'Description with <markup> & quotes.\nA second line.';
  const transcript = '**Words from the recording.**\n\nAnother paragraph.\n\n<script>window.unsafeTranscript = true</script>';
  const file = () => new File([Uint8Array.from(atob(testMP3Data), char => char.charCodeAt(0))], 'New recording.mp3', {type: 'audio/mpeg'});
  const filenameRequests = [];
  const nativeFetch = window.fetch;
  window.fetch = (input, options) => {
    const path = new URL(input.url || input, location.href).pathname;
    if (path === '/post/files' || /^\/post\/files\/[^/]+\/name$/.test(path)) filenameRequests.push(path);
    return nativeFetch(input, options);
  };
  try {
    const stage = sessionStorage.getItem('audio-stage');
    if (!stage) {
      await wait(() => document.querySelector('[name="audio"]').hidden && document.querySelector('#post-form .CodeMirror'));
      const form = document.querySelector('#post-form');
      const section = form.querySelector('[data-audio-editor]');
      assert(section.hidden && section.querySelector('fieldset').disabled, 'Unused audio must not block validation.');
      form.elements.title.value = 'Audio component review'; form.elements.slug.value = 'audio-component-review';
      await addTestComponent(form.querySelector('[data-component-add="audio"]'));
      assert(!section.hidden && document.activeElement === section.querySelector('[data-audio-upload]'), 'Adding audio must focus Upload MP3.');
      assert(!section.querySelector('.compact-markdown-editor'), 'Wait for an MP3 before opening the transcript editor.');
      form.noValidate = true;
      form.requestSubmit();
      await wait(() => section.querySelector('[data-component-error]:not([hidden])'));
      form.noValidate = false;
      const browse = section.querySelector('[data-audio-browse]');
      browse.click();
      await wait(() => document.querySelector('.download-library input[type="radio"]'));
      const dialog = document.querySelector('.download-library');
      assert(dialog.querySelectorAll('input[type="radio"]').length === 1 && !dialog.textContent.includes('Notes.txt') && !dialog.textContent.includes('preview.pdf'), 'The audio library must show only MP3 files.');
      const use = dialog.querySelector('[data-file-confirm]');
      const selection = dialog.querySelector('[data-file-selection]');
      assert(dialog.querySelector('h2').textContent === 'Choose an MP3' && dialog.querySelector('label[for="file-library-query"]').textContent === 'Search MP3 files' &&
        use.textContent === 'Use MP3' && use.disabled && selection.textContent === 'No MP3 selected', 'The empty audio chooser must identify its file type and action.');
      dialog.querySelector('input[type="radio"]').click();
      assert(selection.textContent === 'Review recording.mp3' && !form.elements.audio.value, 'The selected filename must appear before the draft changes.');
      use.click();
      await wait(() => !dialog.isConnected);
      assert(!section.querySelector('fieldset').disabled && !section.querySelector('audio').hidden, 'Selecting an MP3 must enable fields and preview.');
      assert(!form.querySelector('#editor-errors').textContent.trim() && !section.querySelector('[data-component-error]:not([hidden])'), 'Choosing a valid MP3 must clear both error messages.');
      set(form.querySelector('#audio-title'), title);
      set(form.querySelector('#audio-description'), description);
      const transcriptEditor = section.querySelector('.compact-markdown-editor .CodeMirror').CodeMirror;
      assert(!form.querySelector('#audio-description').nextElementSibling.classList.contains('compact-markdown-editor'),
        'Only the transcript supports Markdown.');
      transcriptEditor.setValue(transcript);
      section.querySelector('[data-audio-download]').click();
      assert(JSON.parse(form.elements.audio.value).hideDownload && !section.querySelector('[data-component-unsaved]').hidden, 'The download preference must be saved and marked unsaved.');
      const original = form.elements.audio.value;
      let originalName = section.querySelector('[data-audio-name]').textContent;
      assert(originalName.endsWith('.mp3'), 'The selected filename must be visible separately from the optional title.');
      const upload = section.querySelector('[data-audio-file]');
      const transfer = new DataTransfer(); transfer.items.add(file());
      const uploadStatus = section.querySelector('[data-audio-status]');
      const sender = section.querySelector('[data-single-file-upload]');
      sender.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        assert(ctx.request.action === '/post/files/upload?kind=mp3' && [...ctx.request.body.keys()].join(',') === 'file',
          'Audio upload must send just the selected file through HTMX.');
        ctx.fetch = () => Promise.reject(new TypeError('Test connection failure'));
      }, {once: true});
      upload.files = transfer.files; upload.dispatchEvent(new Event('change', {bubbles: true}));
      await wait(() => !form.dataset.uploading && uploadStatus.querySelector('[data-upload-retry]'));
      assert(form.elements.audio.value === original && !section.closest('dialog').querySelector('[data-request-error]'),
        'An upload connection failure must leave the recording untouched and offer one retry.');
      uploadStatus.querySelector('[data-upload-retry]').click();
      await wait(() => !form.dataset.uploading && uploadStatus.textContent === 'MP3 uploaded.');
      assert(form.querySelector('#audio-title').value === title && transcriptEditor.getValue() === transcript, 'Replacement uploads must preserve authored fields.');
      originalName = section.querySelector('[data-audio-name]').textContent;
      // Use a different valid recording ID to exercise replacement and Undo.
      const second = new DataTransfer();
      const bytes = Uint8Array.from(atob(testMP3Data), char => char.charCodeAt(0)); bytes[bytes.length - 1] ^= 1;
      second.items.add(new File([bytes], 'Replacement.mp3', {type: 'audio/mpeg'}));
      upload.files = second.files; upload.dispatchEvent(new Event('change', {bubbles: true}));
      await wait(() => !form.dataset.uploading && !section.querySelector('[data-audio-recovery]').hidden);
      assert(form.querySelector('#audio-title').value === title && JSON.parse(form.elements.audio.value).hideDownload, 'Replacing audio must preserve title and download setting.');
      assert(section.querySelector('[data-audio-name]').textContent === 'Replacement.mp3', 'Replacement must display its filename.');
      const replacement = JSON.parse(form.elements.audio.value);
      section.querySelector('[data-audio-recovery] button').click();
      assert(section.querySelector('[data-audio-name]').textContent === originalName, 'Undo must restore the selected filename.');
      assert(form.elements.audio.value === original, 'Undo replacement must restore the full audio source.');

      browse.focus();
      browse.click();
      const library = document.querySelector('.download-library');
      const choices = () => [...library.querySelectorAll('input[type="radio"]')];
      await wait(() => choices().length === 2);
      const current = choices().find(choice => choice.value === JSON.parse(original).id);
      assert(current.disabled && current.closest('li').textContent.includes('Current MP3'), 'The chooser must identify and disable the current recording.');
      choices().find(choice => choice.value === replacement.id).click();
      library.querySelector('[data-file-cancel]').click();
      await wait(() => !library.isConnected);
      assert(form.elements.audio.value === original && document.activeElement === browse, 'Cancel must keep the original audio and restore focus.');

      browse.click();
      const replaceDialog = document.querySelector('.download-library');
      await wait(() => replaceDialog.querySelector('input[type="radio"]:not(:disabled)'));
      replaceDialog.querySelector('input[type="radio"]:not(:disabled)').click();
      const filtered = replaceDialog.querySelector('input[type="search"]');
      set(filtered, 'nothing matches this filename');
      await wait(() => replaceDialog.querySelector('[data-file-results]')?.dataset.fileQuery === filtered.value);
      const replace = replaceDialog.querySelector('[data-file-confirm]');
      assert(!replaceDialog.querySelector('input[type="radio"]') && !replace.disabled && replace.textContent === 'Replace MP3' &&
        replaceDialog.querySelector('[data-file-selection]').textContent === 'Replacement.mp3' && form.elements.audio.value === original,
        'Filtering out the selected file must leave its name and the replacement action visible without changing the draft.');
      replace.click();
      await wait(() => !replaceDialog.isConnected);
      assert(form.elements.audio.value === JSON.stringify(replacement) && form.querySelector('#audio-transcript').value === transcript,
        'The confirmed library replacement must preserve the same authored settings as an upload.');
      sender.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        ctx.fetch = () => Promise.reject(new TypeError('Test connection failure'));
      }, {once: true});
      upload.files = transfer.files;
      upload.dispatchEvent(new Event('change', {bubbles: true}));
      await wait(() => !form.dataset.uploading && uploadStatus.querySelector('[data-upload-retry]'));
      section.querySelector('[data-audio-recovery] button').click();
      assert(form.elements.audio.value === original && !uploadStatus.querySelector('[data-upload-retry]'),
        'Undo must restore the original file and discard a pending retry.');
      await removeTestComponent(section.querySelector('[data-component-remove]'));
      assert(section.hidden && !form.elements.audio.value && section.querySelector('fieldset').disabled, 'Removal must clear and disable audio fields.');
      await undoTestComponent(form.querySelector('[data-component-undo="audio"]'));
      assert(form.elements.audio.value === original && form.querySelector('#audio-transcript').value === transcript, 'Component Undo must restore all details.');
      setTestComponentSource(await addTestComponent(form.querySelector('[data-component-add="video"]')), {url: 'https://youtu.be/M7lc1UVf-VE'});
      await moveTestComponent(section, 'down');
      assert(form.elements.componentOrder.value === '["video","audio"]', 'Audio must use shared component ordering.');
      await removeTestComponent(form.querySelector('[data-video-editor] [data-component-remove]'));
      assert(!form.elements.content.required, 'An audio-only post must be allowed.');
      const repeated = await addTestComponent(form.querySelector('[data-component-add="audio"]'));
      setTestComponentSource(repeated, original);
      await closeComponentSettings(form);
      await wait(() => JSON.parse(form.elements.componentOrder.value).length === 2);
      form.querySelector('[name="published"][value="on"]').checked = true;
      form.dispatchEvent(new Event('input', {bubbles: true}));
      await wait(() => Object.keys(localStorage).some(key => key.startsWith('hyperserver.blog.draft.v1:') &&
        localStorage.getItem(key).includes(repeated.dataset.componentId)));
      assert(!filenameRequests.length, 'Choosing or uploading audio must reuse the filename from that response.');
      sessionStorage.setItem('audio-filename', originalName);
      sessionStorage.setItem('audio-stage', 'recover'); location.reload(); return;
    }
    if (stage === 'recover') {
      await wait(() => !document.querySelector('[data-draft-recovery]').hidden);
      document.querySelector('[data-draft-restore]').click();
      const form = document.querySelector('#post-form');
      const order = JSON.parse(form.elements.componentOrder.value);
      const names = [...form.querySelectorAll('[data-audio-name]')];
      assert(form.querySelector('#audio-title').value === title && form.querySelector('#audio-transcript').value === transcript &&
        order.length === 2 && order[0] === 'audio' && order[1].startsWith('audio:'), 'Recovery must preserve both Audio components and their order.');
      assert(names.length === 2 && names.every(name => name.textContent === 'Selected MP3'), 'Recovered audio must show readable labels while the filename loads.');
      await wait(() => names.every(name => name.textContent === sessionStorage.getItem('audio-filename')));
      assert(filenameRequests.join() === '/post/files/' + JSON.parse(form.elements.audio.value).id + '/name',
        'Both recovered components must share one request for their MP3.');
      sessionStorage.setItem('audio-stage', 'reader'); form.requestSubmit(); return;
    }
    await wait(() => document.querySelector('.post-body .audio-component audio'));
    const component = document.querySelector('.post-body .audio-component');
    const player = component.querySelector('audio');
    assert(player.controls && player.preload === 'none' && !player.autoplay && player.paused, 'Native playback must wait for the reader.');
    assert(component.querySelector('h3').textContent === title && component.textContent.includes(description) && !component.querySelector('markup') && !window.unsafeTranscript, 'Audio details must render safely.');
    assert(!component.querySelector('[download]'), 'The download preference must hide the separate download link.');
    const details = component.querySelector('details'); details.querySelector('summary').click();
    assert(details.open && details.querySelector('strong').textContent === 'Words from the recording.' && !details.querySelector('script'), 'The transcript must expand below the player as safe Markdown.');
    assert(document.documentElement.scrollWidth <= innerWidth + 1, 'Audio must fit the viewport.');
    player.load();
    await wait(() => player.readyState >= 1 || player.error);
    assert(!player.error && player.duration > 2, 'The browser must decode uploaded MP3 bytes.');
    player.currentTime = 1;
    await wait(() => !player.seeking);
    assert(Math.abs(player.currentTime - 1) < .15, 'Seeking must work.');
    await htmx.ajax('GET', document.querySelector('a[href^="/post/update/"]').getAttribute('href'), {target: '#article-content', swap: 'innerHTML'});
    await wait(() => document.querySelector('#audio-title'));
    assert(document.querySelector('#audio-title').value === title && !document.querySelector('[data-audio-editor] [data-component-unsaved]:not([hidden])'), 'Reopening must retain details with a clean saved indicator.');
    const savedNames = [...document.querySelectorAll('#post-form [data-audio-name]')];
    assert(savedNames.length === 2 && savedNames.every(name => name.textContent === sessionStorage.getItem('audio-filename')) && !filenameRequests.length,
      'Reopening must render both saved filenames immediately without a metadata request.');
    sessionStorage.removeItem('audio-filename');
    sessionStorage.removeItem('audio-stage'); await report('PASS');
  } catch (error) { await report(error.stack || String(error)); }
})();
