import './media.js';

document.documentElement.toggleAttribute('data-htmx-unavailable', !window.htmx);

// Direct visits load the writing module in the layout. On other pages, load
// it once when HTMX first brings in an editor, including on history restore.
let writingFailed = false;
function checkWritingTools() {
  if (document.querySelector('[data-draft-status][hidden]')) writingFailed = true;
}

async function loadWritingTools() {
  if (!document.querySelector('.editor-loading')) return;
  document.removeEventListener('htmx:after:process', loadWritingTools);
  document.documentElement.classList.add('loading');
  // Draft recovery also works with the native textarea if EasyMDE fails.
  await import('/assets/lib/easymde/easymde.min.js').catch(() => {});
  await import('./writing.js').catch(() => { writingFailed = true; });
  checkWritingTools();
  document.documentElement.classList.remove('loading');
}
if (document.querySelector('.editor-loading')) {
  document.addEventListener('DOMContentLoaded', checkWritingTools, {once: true});
} else {
  document.addEventListener('htmx:after:process', loadWritingTools);
}

const editorVersion = new URL(import.meta.url).pathname.split('/')[2];
document.addEventListener('htmx:config:request', ({detail: {ctx}}) => {
  // A failed module import is cached for this document. Let the next editor
  // navigation get a fresh document through the existing version check.
  if (ctx.request.method === 'GET' && !writingFailed) {
    ctx.request.headers['X-Blog-Editor-Version'] = editorVersion;
  }
});

document.addEventListener('click', event => {
  const preview = event.target.closest('[data-preview-profile-theme]');
  if (preview) {
    const {theme, darkMode} = preview.form.elements;
    const selected = theme.value + (darkMode.checked ? '-dark' : '');
    window.open('/?preview-theme=' + encodeURIComponent(selected), '_blank', 'noopener');
  }
});

// Browser Back can restore a whole document without contacting the server.
// HTMX history already fetches fresh content. Refresh native restored lists too.
window.addEventListener('pageshow', event => {
  if (event.persisted && ['/post/manage', '/pages'].includes(location.pathname)) location.reload();
});

const mobileLayout = matchMedia('(max-width: 767px)');

// Keep one set of admin links: expanded on desktop, a disclosure on mobile.
const accountMenu = document.querySelector('.account-menu');
function positionAccountMenu() {
  if (!accountMenu) return;
  const summary = accountMenu.querySelector('summary');
  const focused = document.activeElement;
  const hadFocus = accountMenu.contains(focused);
  accountMenu.open = !mobileLayout.matches;
  summary.hidden = !mobileLayout.matches;
  if (mobileLayout.matches && hadFocus) summary.focus({preventScroll: true});
  else if (focused === summary) accountMenu.querySelector('a').focus({preventScroll: true});
}
mobileLayout.addEventListener('change', positionAccountMenu);
positionAccountMenu();
if (accountMenu) accountMenu.dataset.ready = '';

// Native disclosure controls work without JavaScript. Add familiar dismissal
// behavior, including for action menus inserted by HTMX navigation.
document.addEventListener('click', event => {
  for (const menu of document.querySelectorAll('.action-menu[open], .post-time-menu[open]')) {
    if (menu.querySelector('summary').hidden) continue;
    if (!menu.contains(event.target) || event.target.closest('a, button')) menu.open = false;
  }
});
document.addEventListener('keydown', event => {
  if (event.key !== 'Escape') return;
  const menu = event.target.closest('.action-menu[open], .post-time-menu[open]');
  if (menu && !menu.querySelector('summary').hidden) {
    menu.open = false;
    menu.querySelector('summary').focus({preventScroll: true});
    event.preventDefault();
  }
});
document.addEventListener('focusin', event => {
  for (const menu of document.querySelectorAll('.post-time-menu[open]')) {
    if (!menu.contains(event.target)) menu.open = false;
  }
});

// Let writes finish, but do not apply their redirects or refreshed lists to a
// different article. Delete confirmations also belong to the article that opened them.
const articleRequests = new WeakMap();
document.addEventListener('htmx:before:request', ({detail: {ctx}}) => {
  if (ctx.sourceElement.matches('#post-form, #page-form, [data-content-delete], [data-content-publish]')) {
    articleRequests.set(ctx, document.querySelector('#article-content')?.firstElementChild);
  }
});
function discardStaleArticleResponse(event) {
  const {ctx} = event.detail;
  if (!articleRequests.has(ctx)) return;
  if (articleRequests.get(ctx)?.isConnected && ctx.request.headers['HX-Current-URL'] === location.href) return;
  delete ctx.hx.trigger;
  event.preventDefault();
}
document.addEventListener('htmx:before:response', discardStaleArticleResponse, true);
document.addEventListener('htmx:after:request', discardStaleArticleResponse, true);

// Templates own the result HTML. Preserve only the user's place across swaps.
const positions = new WeakMap();
document.addEventListener('htmx:before:swap', event => {
  const {ctx} = event.detail;
  const target = typeof ctx.target === 'string' ? document.querySelector(ctx.target) : ctx.target;
  if (target?.id === 'article-content') document.querySelector('#dialog-host dialog:has([data-content-delete])')?.remove();
  if (ctx.response?.status !== 200 || !['management-results', 'revision-preview'].includes(target?.id)) return;
  let href = document.activeElement?.closest('a')?.getAttribute('href');
  if (target.id === 'management-results') {
    const form = ctx.sourceElement;
    const id = form.action.split('/').pop();
    const rows = [...target.querySelectorAll('[data-content-id]')];
    const index = rows.findIndex(row => row.dataset.contentId === id);
    const next = rows[index + 1] || rows[index - 1];
    href = next?.querySelector('.page-manager-actions a')?.getAttribute('href');
  }
  positions.set(ctx, {href, target: target.id, x: scrollX, y: scrollY});
});
document.addEventListener('htmx:after:swap', event => {
  const position = positions.get(event.detail.ctx);
  if (!position) return;
  positions.delete(event.detail.ctx);
  const links = document.querySelectorAll('#management-results a, .revision-list a');
  const focus = [...links].find(link => link.getAttribute('href') === position.href) ||
    (position.target === 'management-results' ? document.querySelector('.management-search input') || document.querySelector('.page-create') :
      document.querySelector('.revision-list [aria-current]'));
  focus?.focus({preventScroll: true});
  window.scrollTo({left: position.x, top: position.y, behavior: 'instant'});
});

// Native suggestions replace the last comma-separated tag, keeping earlier tags.
// Without JavaScript, the same field still accepts ordinary comma-separated input.
const tagChoices = new WeakMap();
function updateTagSuggestions(input) {
  if (!tagChoices.has(input)) tagChoices.set(input, [...input.list.options].map(option => option.dataset.tag));
  const prefix = input.value.slice(0, input.value.lastIndexOf(',') + 1);
  const used = prefix.split(',').map(tag => tag.trim().normalize('NFC').toLowerCase());
  input.list.replaceChildren(...tagChoices.get(input).filter(tag => !used.includes(tag)).map(tag => {
    const option = new Option(tag, prefix ? prefix.trimEnd() + ' ' + tag : tag);
    option.dataset.tag = tag;
    return option;
  }));
}
for (const name of ['input', 'change']) {
  document.addEventListener(name, event => {
    if (event.target.matches('input[name="tags"]')) updateTagSuggestions(event.target);
  });
}

function initialize(root) {
  root.querySelectorAll('input[name="tags"]').forEach(updateTagSuggestions);
  const selector = 'dialog[data-admin-dialog]:not([open])';
  if (root.matches?.(selector)) root.showModal();
  root.querySelectorAll(selector).forEach(dialog => dialog.showModal());
}
document.addEventListener('htmx:after:process', event => initialize(event.target));
document.addEventListener('click', event => {
  const close = event.target.closest('[data-close-dialog]');
  if (close) close.closest('dialog').close();
});
document.addEventListener('htmx:after:swap', event => {
  const {ctx} = event.detail;
  const target = typeof ctx.target === 'string' ? document.querySelector(ctx.target) : ctx.target;
  if (target?.id !== 'revision-preview') return;
  const selected = target.querySelector('[data-revision]')?.dataset.revision;
  if (!selected) return;
  // Keep long lists in place during selection. Deletions return an updated list.
  for (const link of document.querySelectorAll('.revision-list a')) {
    if (link.dataset.revision === selected) link.setAttribute('aria-current', 'true');
    else link.removeAttribute('aria-current');
  }
});
initialize(document);
