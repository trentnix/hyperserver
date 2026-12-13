document.addEventListener('DOMContentLoaded', () => setTimeout(async () => {
  const report = message => fetch('/test/result', {method: 'POST', body: message});
  const assert = (condition, message) => { if (!condition) throw new Error(message); };
  const article = document.querySelector('#article-content');
  const pages = document.querySelector('.account-nav a[href="/pages"]');
  const showPages = () => waitForComponent(() => location.pathname === '/pages' && article.querySelector('h1')?.textContent === 'Pages', 'Pages navigation');
  try {
    if (location.search === '?check=late-delete') {
      article.querySelector('a[href^="/post/delete/"]').click();
      const deleteForm = () => document.querySelector('#dialog-host dialog[open] form');
      await waitForComponent(deleteForm, 'delete confirmation');
      const confirmation = deleteForm();
      let release, deletion, finished;
      confirmation.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        deletion = ctx;
        const send = ctx.fetch;
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          assert(response.headers.get('HX-Retarget'), 'Delete must return the refreshed post list.');
          await new Promise(resolve => { release = resolve; });
          return response;
        };
      }, {once: true});
      document.addEventListener('htmx:finally:request', ({detail: {ctx}}) => { if (ctx === deletion) finished = true; });
      confirmation.requestSubmit();
      await waitForComponent(() => release, 'committed deletion');
      // History traversal or a navigation already in flight can change the article under the dialog.
      pages.click();
      await showPages();
      release();
      await waitForComponent(() => finished, 'late delete response');
      assert(article.querySelector('#page-search') && !article.querySelector('#post-search'), 'Post deletion replaced the Pages results.');
      assert(!document.querySelector('#dialog-host dialog[open]'), 'The old confirmation stayed open after navigation.');
    } else if (location.search === '?check=detached-preview') {
      const form = document.querySelector('#post-form');
      await waitForComponent(() => form.querySelector('.CodeMirror'), 'writing editor');
      const embed = await addTestComponent(form.querySelector('[data-component-add="embed"]'));
      embed.querySelector('[id^=embed-url]').value = 'https://example.test/embed';
      embed.querySelector('[id^=embed-title]').value = 'Test embed';
      const preview = embed.querySelector('[data-embed-preview-button]');
      let release, pending, finished;
      let triggered = false;
      document.addEventListener('unexpected-preview-event', () => { triggered = true; });
      preview.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        pending = ctx;
        ctx.fetch = () => new Promise(resolve => {
          release = () => resolve(new Response('', {headers: {'HX-Refresh': 'true', 'HX-Trigger': 'unexpected-preview-event'}}));
        });
      }, {once: true});
      document.addEventListener('htmx:finally:request', ({detail: {ctx}}) => { if (ctx === pending) finished = true; });
      preview.click();
      await waitForComponent(() => release, 'held Embed preview');
      await htmx.ajax('GET', '/pages', {source: pages, target: article, push: 'true'});
      await showPages();
      assert(!preview.isConnected, 'Navigation must remove the preview source.');
      release();
      await waitForComponent(() => finished, 'late preview response');
      assert(!triggered && !pending.keepIndicators && location.pathname === '/pages', 'The detached preview allowed a late refresh or event.');
    } else if (location.pathname === '/post/manage') {
      const create = article.querySelector('a[href="/post/create"]');
      let release, slow, finished;
      create.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        slow = ctx;
        const send = ctx.fetch;
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          await new Promise(resolve => { release = resolve; });
          return response;
        };
      });
      document.addEventListener('htmx:finally:request', ({detail: {ctx}}) => { if (ctx === slow) finished = true; });
      create.click();
      await waitForComponent(() => release, 'held New post response');
      pages.click();
      await showPages();
      assert(slow.request.signal.aborted, 'Newer navigation must abort the older request.');
      release();
      await waitForComponent(() => finished, 'late New post response');
      assert(location.pathname === '/pages' && article.querySelector('h1').textContent === 'Pages', 'The older response replaced Pages.');
      const media = document.querySelector('.account-nav a[href="/media"]');
      const hold = ({detail: {ctx}}) => {
        slow = ctx;
        const send = ctx.fetch || window.fetch.bind(window);
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          const html = await response.text();
          await new Promise(resolve => { release = resolve; });
          return new Response(html, {status: response.status, headers: response.headers});
        };
      };
      const holdResponse = element => element.addEventListener('htmx:before:request', hold, {once: true});
      holdResponse(media);
      release = finished = undefined;
      media.click();
      await waitForComponent(() => release, 'fully read Media response');
      document.querySelector('.account-nav a[href="/post/manage"]').click();
      await waitForComponent(() => location.pathname === '/post/manage' && article.querySelector('h1')?.textContent === 'Posts', 'Posts navigation');
      assert(media.isConnected && slow.request.signal.aborted, 'The header stays mounted when it cancels an older read.');
      release();
      await waitForComponent(() => finished, 'late Media response');
      assert(location.pathname === '/post/manage' && article.querySelector('h1')?.textContent === 'Posts', 'A late response from a mounted link replaced Posts.');
      holdResponse(media);
      release = finished = undefined;
      media.click();
      await waitForComponent(() => release, 'held Media response before Back');
      history.back();
      await showPages();
      release();
      await waitForComponent(() => finished, 'late Media response after Back');
      assert(location.pathname === '/pages' && article.querySelector('h1')?.textContent === 'Pages', 'Back must take precedence over a pending article request.');
      release = finished = undefined;
      const fetchOriginal = window.fetch;
      let restoreSignal;
      window.fetch = async (path, options) => {
        const response = await fetchOriginal(path, options);
        if (String(path) !== '/post/manage' || location.pathname !== '/post/manage') return response;
        restoreSignal = options.signal;
        const html = await response.text();
        await new Promise(resolve => { release = resolve; });
        return new Response(html, {status: response.status, headers: response.headers});
      };
      try {
        history.forward();
        await waitForComponent(() => release, 'held history restore');
        document.body.addEventListener('htmx:finally:request', event => {
          if (event.detail.ctx.request.signal === restoreSignal) finished = true;
        });
        pages.click();
        await showPages();
        assert(restoreSignal.aborted, 'A newer link must cancel the pending history restore.');
        release();
        await waitForComponent(() => finished, 'late history response');
        assert(location.pathname === '/pages' && article.querySelector('h1')?.textContent === 'Pages', 'A newer link must supersede a pending history restore.');
      } finally { window.fetch = fetchOriginal; }
    } else if (location.search === '?check=upload-listeners') {
      const form = document.querySelector('#post-form');
      await waitForComponent(() => form.querySelector('.CodeMirror'), 'writing editor');
      const updates = [];
      const listen = document.addEventListener;
      document.addEventListener = function (type, callback, options) {
        if (type === 'htmx:after:request' && options !== true) updates.push(options?.signal);
        return listen.call(this, type, callback, options);
      };
      const addAudio = () => addTestComponent(form.querySelector('[data-component-add=audio]'));
      const first = await addAudio();
      first.closest('dialog').querySelector('[data-component-cancel]').click();
      await waitForComponent(() => !first.closest('dialog').open, 'first audio settings closed');
      const next = await addAudio();
      assert(updates.length === 0, 'Opening or cloning audio settings must not add document upload listeners.');
      const input = next.querySelector('[data-audio-file]');
      const source = next.querySelector('[data-single-file-upload]');
      let failUpload;
      source.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        ctx.fetch = () => new Promise((_, reject) => { failUpload = () => reject(new TypeError('Connection failed')); });
      }, {once: true});
      const files = new DataTransfer();
      files.items.add(new File(['Test'], 'recording.mp3'));
      input.files = files.files;
      input.dispatchEvent(new Event('change', {bubbles: true}));
      await waitForComponent(() => failUpload, 'in-flight audio request');
      assert(updates.length === 1 && updates[0] && !updates[0].aborted, 'Only the active upload can listen on the document.');
      failUpload();
      await waitForComponent(() => updates[0].aborted, 'upload listeners removed');
      await waitForComponent(() => next.querySelector('[data-upload-retry]'), 'upload recovery');
      document.addEventListener = listen;
    } else {
      const form = document.querySelector('#post-form, #page-form');
      await waitForComponent(() => form.querySelector('.CodeMirror'), 'writing editor');
      form.elements.title.value = 'Only one save';
      form.querySelector('.CodeMirror').CodeMirror.setValue('Preserve these edits.');
      const save = form.querySelector('[data-publication-save]');
      let failResponse, requests = 0;
      form.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
        requests++;
        const send = ctx.fetch;
        ctx.fetch = async (...args) => {
          const response = await send(...args);
          assert(response.headers.get('HX-Redirect'), 'The first save must commit.');
          await new Promise((_, reject) => { failResponse = () => reject(new TypeError('Connection lost after save')); });
        };
      });
      form.requestSubmit();
      await waitForComponent(() => failResponse, 'saved response');
      assert(save.disabled, 'Save must look unavailable while the request is active.');
      form.requestSubmit();
      failResponse();
      await waitForComponent(() => !save.disabled && form.querySelector('[data-request-error]'), 'save restored after lost response');
      assert(requests === 1 && form.isConnected, 'A duplicate submission must not queue behind the first save.');
    }
    await report('PASS');
  } catch (error) { await report(String(error) + '\n' + error.stack); }
}, 0), {once: true});
