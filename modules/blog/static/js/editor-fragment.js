const editorRequests = new WeakSet();
let watchingResponses = false;

// HTMX dispatches on document if navigation removed the source. Check both
// response events because navigation can also occur while fetch reads the body.
export function watchEditorRequest(ctx) {
  editorRequests.add(ctx);
  if (watchingResponses) return;
  watchingResponses = true;
  const guard = event => {
    const {ctx} = event.detail;
    if (editorRequests.has(ctx) && (!ctx.sourceElement.isConnected || Object.keys(ctx.hx).length)) rejectResponse(event);
  };
  document.addEventListener('htmx:before:response', guard, true);
  document.addEventListener('htmx:after:request', guard, true);
}

export function guardEditorFragment(source, check) {
  source.addEventListener('htmx:before:request', ({detail: {ctx}}) => watchEditorRequest(ctx));
  source.addEventListener('htmx:after:request', check);
}

export function isHTML(response) {
  return response.headers.get('Content-Type')?.split(';', 1)[0].trim().toLowerCase() === 'text/html';
}

export function guardEditorSwap(source, target, active, accept) {
  guardEditorFragment(source, event => {
    const {ctx} = event.detail;
    if (!active(ctx) || ctx.request.signal.aborted || !isHTML(ctx.response)) rejectResponse(event);
  });
  source.addEventListener('htmx:before:swap', event => {
    const {ctx, tasks} = event.detail;
    const [task] = tasks;
    // Reject the entire response if HTMX extracted a title, partial or out-of-band swap.
    if (!active(ctx) || ctx.request.signal.aborted || ctx.title || tasks.length !== 1 ||
        task.type !== 'main' || task.sourceElement !== source || task.target !== target ||
        !accept(task.fragment, ctx.response.status)) event.preventDefault();
  });
  source.addEventListener('htmx:error', event => event.stopPropagation());
}

// Pickers return a leading metadata template and optional choices, all for one target.
export function guardPicker(source, target, marker, active) {
  guardEditorSwap(source, target, active, (fragment, status) =>
    status === 200 && fragment.firstElementChild?.matches(marker));
}

// A widget owns its target and accepts only its own HTML.
export function allowEditorFragment(event, active, matches) {
  const {ctx} = event.detail;
  const {status} = ctx.response;
  if (!event.defaultPrevented && active && !ctx.request.signal.aborted &&
      (isHTML(ctx.response) || status === 204) && matches(ctx.text.trimStart(), status)) return true;
  rejectResponse(event);
  return false;
}

function rejectResponse(event) {
  // HTMX dispatches HX-Trigger in finally even when the response is rejected.
  delete event.detail.ctx.hx.trigger;
  event.preventDefault();
}

// Collect only the selected file, not the form around this picker. The
// document listeners must also see a late response from a removed picker.
export async function uploadEditorFragment(source, file, field, {active, onResponse, matches}) {
  const listeners = new AbortController();
  const options = {signal: listeners.signal};
  let request;
  source.addEventListener('htmx:config:request', ({detail: {ctx}}) => {
    request = ctx;
    ctx.request.body = new FormData();
    ctx.request.body.append(field, file);
  }, {...options, once: true});
  source.addEventListener('htmx:before:request', ({detail: {ctx}}) => watchEditorRequest(ctx), options);
  document.addEventListener('htmx:before:cleanup', event => {
    if (event.target.contains?.(source)) request?.request.abort();
  }, options);
  document.addEventListener('htmx:after:request', event => {
    if (event.detail.ctx !== request) return;
    const accepted = allowEditorFragment(event, active(), matches);
    onResponse(request.response, accepted);
  }, {...options, capture: true});
  document.addEventListener('htmx:error', event => {
    if (request && event.detail.ctx === request) event.stopImmediatePropagation();
  }, {...options, capture: true});
  try {
    await htmx.ajax('POST', source.getAttribute('hx-post'), {source});
    return request?.status === 'swapped' ? request.response.status : undefined;
  } finally {
    listeners.abort();
  }
}
