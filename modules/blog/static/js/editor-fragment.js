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

// A widget owns its target and accepts only its own HTML.
export function allowEditorFragment(event, active, matches) {
  const {ctx} = event.detail;
  const {status, headers} = ctx.response;
  const html = headers.get('Content-Type')?.split(';', 1)[0].trim() === 'text/html';
  if (!event.defaultPrevented && active && !ctx.request.signal.aborted &&
      (html || status === 204) && matches(ctx.text.trimStart(), status)) return true;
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
