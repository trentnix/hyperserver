import {focusField, markField, showFieldValidationError} from './forms.js';
import {destroyMarkdownEditors, refreshCompactMarkdownEditors} from './markdown-editor.js';
import {allowEditorFragment, guardEditorFragment} from './editor-fragment.js';

// Each opening has its own edit, even when the same component is reopened.
// The editor owns placement and undo. Only the dialog holds the pending request.
export function createComponentSettings(dialog, {showPending, onClose}) {
  const form = dialog.closest('form');
  const body = dialog.querySelector('.component-dialog-body');
  const feedback = dialog.querySelector('#component-settings-feedback');
  const done = dialog.querySelector('[data-component-done]');
  let active;

  // HTMX needs to process the button in this locally cloned dialog.
  queueMicrotask(() => { if (done.isConnected) window.htmx?.process(done); });

  function open(edit, {section, source, callbacks}) {
    if (active?.edit.type !== edit.type) {
      if (active) deactivate();
      active = {edit, section, source, callbacks, snapshot: callbacks.snapshot()};
      if (edit.addition) {
        section.dataset.componentPending = '';
        showPending();
        callbacks.add?.();
      }
      section.classList.add('component-panel-active');
      section.querySelector('.album-editor-heading').after(feedback);
      dialog.setAttribute('aria-labelledby', section.getAttribute('aria-labelledby'));
      body.scrollTo(0, 0);
      if (!dialog.open) dialog.showModal();
      refreshCompactMarkdownEditors(section);
    }
    callbacks.focus();
  }

  function deactivate() {
    destroyMarkdownEditors(active.section);
    cancelCheck(active);
    active.section.classList.remove('component-panel-active');
    active = undefined;
  }

  function close({discard = false} = {}) {
    const session = active;
    if (!session || form.dataset.uploading) return;
    // Let a focused field serialize its final input before ending the session.
    if (dialog.contains(document.activeElement)) document.activeElement.blur();
    if (active !== session || form.dataset.uploading) return;
    const {edit, section, source, callbacks, snapshot} = session;
    deactivate();
    dialog.close();
    if (edit.addition) delete section.dataset.componentPending;
    if (discard) {
      const previous = source.value;
      callbacks.restore(snapshot);
      if (!edit.addition && source.value !== previous) source.dispatchEvent(new Event('input', {bubbles: true}));
      for (const control of section.querySelectorAll('[data-error-description]')) {
        const message = document.getElementById(control.dataset.errorDescription);
        if (message?.hasAttribute('data-field-error') && (edit.addition || control.validity?.valid)) markField(control, false);
      }
    }
    onClose(edit, {discard, snapshot});
  }

  function clearFeedback() {
    feedback.replaceChildren();
    feedback.hidden = true;
  }

  function cancelCheck(session) {
    const pending = session.validation;
    session.validation = undefined;
    pending?.request.abort();
    done.removeAttribute('aria-busy');
    done.removeAttribute('aria-disabled');
    clearFeedback();
  }

  function validationBody() {
    const session = active;
    if (!session || session.validation || form.dataset.uploading) return;
    const {section, source} = session;
    if (document.activeElement !== done && dialog.contains(document.activeElement)) document.activeElement.blur();
    if (active !== session || form.dataset.uploading) return;
    clearFeedback();
    const invalid = [...section.querySelectorAll('input, select, textarea')].filter(control => control.willValidate && !control.validity.valid);
    if (invalid.length) {
      for (const control of invalid) {
        if (control.id) showFieldValidationError(control);
        else control.reportValidity();
      }
      focusField(invalid[0]);
      return;
    }
    return new URLSearchParams({id: session.edit.type, source: source.value});
  }

  done.addEventListener('click', () => {
    // Without HTMX, keep local validation and let Save validate on the server.
    if (!window.htmx && validationBody()) close();
  });
  done.addEventListener('htmx:config:request', event => {
    const fields = validationBody();
    if (fields) event.detail.ctx.request.body = fields;
    else event.preventDefault();
  });
  done.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
    active.validation = ctx;
    done.setAttribute('aria-busy', 'true');
    done.setAttribute('aria-disabled', 'true');
  });
  guardEditorFragment(done, event => {
    const {ctx} = event.detail;
    allowEditorFragment(event, active?.validation === ctx && !form.dataset.uploading &&
      active.source.value === ctx.request.body.get('source'),
      (html, code) => code === 204 || html.startsWith('<p data-component-settings-error'));
  });
  done.addEventListener('htmx:error', event => event.stopPropagation());
  done.addEventListener('htmx:finally:request', ({detail: {ctx}}) => {
    const session = active;
    if (session?.validation !== ctx || !form.isConnected) return;
    session.validation = undefined;
    done.removeAttribute('aria-busy');
    done.removeAttribute('aria-disabled');
    const {section, source} = session;
    const value = ctx.request.body.get('source');
    const valid = ctx.response?.status === 204 && ctx.status === 'swapped' && !ctx.request.signal.aborted;
    // An input method can commit text on blur after the request was sent.
    if (valid && source.value === value && !form.dataset.uploading && section.contains(document.activeElement)) {
      document.activeElement.blur();
    }
    if (active !== session || !form.isConnected) return;
    const changed = source.value !== value || form.dataset.uploading;
    if (!changed && valid) {
      close();
      return;
    }
    let message = feedback.firstElementChild;
    if (!message) {
      message = dialog.querySelector('[data-component-settings-error-template]').content.firstElementChild.cloneNode(true);
      message.textContent = changed ? 'The component changed while checking. Choose Done again.' : 'Could not check the component. Try again.';
      feedback.replaceChildren(message);
    }
    feedback.hidden = false;
    if (!changed || !section.contains(document.activeElement)) message.focus();
  });
  done.addEventListener('htmx:before:cleanup', () => { if (active) cancelCheck(active); });

  dialog.querySelector('[data-component-cancel]').addEventListener('click', () => close({discard: true}));
  dialog.addEventListener('input', event => {
    const control = event.target;
    if (feedback.parentElement?.contains(control) && !feedback.querySelector('[data-editor-feedback-sign-in]')) clearFeedback();
    if (control.validity?.valid && control.dataset.errorDescription === control.id + '-error') markField(control, false);
  });
  dialog.addEventListener('cancel', event => {
    // Native file inputs also emit a bubbling cancel event.
    if (event.target !== dialog) return;
    event.preventDefault();
    close({discard: true});
  });
  dialog.addEventListener('keydown', event => {
    // Component fields share the editor form. Enter in a text field must not
    // implicitly save while the dialog is open.
    if (event.key === 'Enter' && !event.isComposing && event.target.matches('input:not([type]), input:is([type=text], [type=url], [type=search], [type=number])')) {
      event.preventDefault();
    }
  });

  return {
    body, open, close,
    get current() { return active?.edit; },
    get validating() { return Boolean(active?.validation); }
  };
}
