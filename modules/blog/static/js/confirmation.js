// Editor confirmations share the site's styling without replacing the browser's
// mandatory beforeunload warning. Only an explicit action can continue the work.
(() => {
  let pending = false;

  window.blogConfirm = ({title, message, action, cancel = 'Cancel'}, proceed, decline = () => {}) => {
    if (pending) { decline(); return; }
    pending = true;
    const previousFocus = document.activeElement;
    const dialog = document.querySelector('#editor-confirmation-template').content.firstElementChild.cloneNode(true);
    dialog.querySelector('h2').textContent = title;
    dialog.querySelector('p').textContent = message;
    dialog.querySelector('[data-confirm-cancel]').textContent = cancel;
    dialog.querySelector('[data-confirm-accept]').textContent = action;

    let finished = false;
    function finish(accepted) {
      if (finished) return;
      finished = true;
      dialog.close();
      dialog.remove();
      pending = false;
      if (previousFocus?.isConnected) previousFocus.focus({preventScroll: true});
      if (accepted) proceed();
      else decline();
    }
    dialog.querySelector('[data-confirm-cancel]').addEventListener('click', () => finish(false));
    dialog.querySelector('[data-confirm-accept]').addEventListener('click', () => finish(true));
    dialog.addEventListener('cancel', event => {
      event.preventDefault();
      finish(false);
    });
    dialog.addEventListener('close', () => finish(false));
    document.body.append(dialog);
    dialog.showModal();
  };
})();
