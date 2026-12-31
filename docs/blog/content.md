# Writing and site content

## Posts

Use **Posts → New post** to write a title and Markdown body. Choose **Draft**, **Publish**, or **Schedule** before saving. To schedule a currently published post, save it as a draft first. Saving a scheduled post as a draft cancels its schedule.

In a new post, choose **Import**. On phones, it’s under **More**. Choose or drop a folder containing exactly one Markdown file and the local images it references. Keep the image paths relative to the Markdown file. If any file is missing or extra, choose a corrected folder. You can choose a Markdown file by itself if it references no local images. Import accepts UTF-8 Markdown up to 256 KiB and PNG, JPEG, or GIF images. It preserves image sizes, alt text, and authored links. If the file contains HyperServer component data or placement markers, remove them before importing.

Choose **Open draft**. If import would replace unsaved post content, components, or the publication setting, it asks before uploading. Import keeps the other fields and uses the file name as the title if the title is blank. Review the result, then choose **Save draft**. If import fails, the picker appears with the attempted folder or file and the reason. If an upload fails or you cancel after uploads begin, completed uploads remain stored.

Set `timeZone` in `modules/blog/config.yaml` to an IANA name such as `America/Chicago`, then restart the blog. The default is `UTC`. The setting applies to scheduling, publication dates, and new Events. Events can use a different time zone. A change to the setting preserves the publication time of existing schedules and the time zone of saved Events.

Publishing a previously published draft immediately keeps its previous publication date. Scheduling it sets a new one. Scheduled posts become public at the saved time without a background worker, so keep the server clock accurate.

The Posts list groups Drafts, Scheduled, and Published content. Search matches current titles, tags, summaries, and Markdown, ranked in that order within each group. Empty Drafts and Scheduled groups are hidden. Searching hides every empty group.

**Cancel** returns to the post, management list, or History view that opened the editor. Markdown does not allow raw HTML.

## Series

Use **Series** in the post editor to create a series or find one by name or member content. Search for posts to add, then arrange their order. Each post can belong to one series of up to 100 posts. Authors manage their own posts and series. Admins can manage all series.

Saving applies the post and series changes together. If you remove the post you are editing, **Undo removal** restores your unsaved series edits. If you save without undoing, the series keeps its saved name and the other members keep their saved order. If no members remain, the series is deleted.

If someone else edits the same series first, the save preserves your edits and reports a conflict. Use the recovery link to reload the saved series without losing your post edits. A series-only change does not create a post revision. Restoring a post revision does not change its series.

Readers see the series name, previous and next links, and a collapsible list of published members. Draft and scheduled members keep their order but do not appear until published. Deleting a post removes its membership.

## Slugs and tags

Leave a slug blank to generate it from the title. Generated collisions get `-2`, `-3`, or the next available suffix. Custom slugs must be unique within their content type. Posts and pages have separate URL namespaces. Slugs allow lowercase ASCII letters, digits, and hyphens, up to 120 characters. If a title produces no usable slug, enter one yourself.

Changing a title preserves its existing slug. Changing a slug breaks old links. Editors warn when changing URLs of current or previously published content. Never-published drafts do not warn. Without JavaScript, the field shows the warning but cannot request confirmation.

Tags are optional search keywords, not public navigation. Enter comma-separated labels or choose suggestions. Saves normalize case and spacing and remove duplicates. Each item allows 20 tags of 50 characters each. Tags are included in history and browser recovery copies.

## Pages

Pages have a title, slug, optional parent, preview description/image, display order, and publication setting. **More → New subpage** selects the current page as parent. Each parent chooses whether to hide subpage previews, show a list, or show preview blocks. Blocks use two columns except on mobile.

About and Projects are ordinary pages with slugs `about` and `projects`, served at `/about` and `/projects`. Other pages use `/page/{slug}`. To make a Projects gallery, enable preview blocks and add projects as subpages. Legacy `/project/s/{slug}` links remain readable.

Navigation shows published top-level pages and their immediate children. Deeper pages remain reachable through their URLs and parent previews. Explicit display orders sort first, lowest first. Remaining pages and ties sort by most recently updated. Hiding body previews does not hide navigation links.

Draft pages and descendants of draft parents return 404 to visitors. Administrators can edit the whole tree. Move or delete subpages before deleting their parent. Pages can have empty bodies and do not appear in RSS or Recent Posts. Page search returns a flat list. Clear it to return to the tree.

## Site Profile

Edit the name, short bio, portrait, and favicon through **Site Profile**. Clearing an image restores its default. The administrator email comes from module configuration, not Site Profile.

Administrators can choose **Default**, **Thanksgiving**, or **Christmas** under **Theme**. Readers start in light mode unless you select **Default to dark mode**. The button in the lower-right corner lets each reader switch modes and remembers the choice in that browser.

Choose **Preview theme** to try the selected theme and default mode in a new tab. The preview follows you as you browse that tab. Choose **Exit preview** to return to your reading appearance. Choose **Save profile** to apply the theme and set the default for readers. Profile history includes the theme and default mode.

Images can be uploaded, selected from Media, or supplied as local absolute paths or HTTPS URLs. Use PNG for uploaded favicons. Upload controls require JavaScript. See [images](media.md) for privacy and local-file setup.

## Saved versions

**History** appears after more than one version exists. Posts and pages expose it in their management lists and **More** menus. Site Profile has a History button.

**Edit this version** opens older writing for editing without saving. **Restore this version** applies it immediately and records a new version. Both preserve intervening history. Restoring post/page writing leaves the current slug, publication state, schedule, and page placement unchanged.

Identical content creates no new history and cannot be restored redundantly. If another tab has saved first, stale edits and restores are rejected. Open the current editor in another tab to compare changes.

Older revisions can be deleted. The latest version is protected. Deleting a revision does not delete current content, images, backups, or browser copies. Deleting a post or page removes its history.

Historical images do not become public merely because history references them. If an image was deleted, edit the affected version to replace or remove the reference before saving or restoring.

## Unsaved writing

Components show **Unsaved changes** when their settings or position differ from the saved post or page. Saving or returning a component to its saved values clears the indicator.

With JavaScript enabled, post and page editors save recovery copies in the browser. Reopen the editor to recover unsaved work. Choose a copy by time and title. Copies with the same time and title also show a number and a short excerpt when available. **Restore copy** loads the selection into the editor. **Discard copy** removes only the selected copy.

Saving clears this editor’s copy and the copy you restored. Other copies and newer edits stay available.

Copies are separate by account, editor, and tab. They remain after logout, expire after seven days, and are cleaned up when an editor next opens. They are not encrypted, synced, or included in backups. Use a private browser profile on shared devices. Profile and authentication forms do not have recovery copies.

Editors warn about unsaved changes before navigation. Browsers may suppress reload/close warnings. Save to the server before clearing browser data.

## Reader navigation and sharing

All Posts lists 30 published posts per page, grouped by month. In `modules/blog/config.yaml`, `recentPostCount` sets the number of Recent Posts and must be positive. `rssPostLimit` sets the number of full posts in RSS and defaults to 50. Use `0` for no feed limit. Restart after changing either setting.

Search at `/search` matches literal phrases in public titles, tags, summaries, and Markdown, in that rank order. It excludes drafts, future posts, hidden descendants, and history. It returns up to 50 matches with a total count.

Search is limited to 30 requests/minute per IP and two seconds of database work. Search responses are not cached. A bounded cache reuses normalized bodies, but search still scans content rather than using a full-text index. See [search limits and benchmarks](../performance.md#blog-search).

Public pages include canonical URLs, descriptions, and Open Graph metadata. Summaries fall back to the site bio. Sharing images use the selected preview, then the first suitable content image, then the site portrait. SVGs are skipped. With no suitable image, sharing is text-only. Page preview blocks use a bundled placeholder when no preview image is selected.

Set `http.publicOrigin` to the deployed address. Sharing URLs never come from untrusted Host headers. Drafts, future posts, hidden descendants, editors, and authentication pages omit sharing metadata. Sharing services may cache older previews.

`/sitemap.xml` lists public content. It supports one sitemap of at most 50,000 URLs or 50 MiB. `/robots.txt` allows crawling and advertises that sitemap. Neither is an access-control mechanism.

## Public response cache

Set `cachePublicResponses: true` in `modules/blog/config.yaml` and restart to cache anonymous HTML in the blog process. The default is off. Leave it off if custom templates or callbacks personalize HTML for requests without cookies or credentials.

The cache covers the home page, published posts and pages, and All Posts. It keeps full documents separate from HTMX article updates. Requests with cookies, credentials, or browser cache directives bypass it, as do setup, admin, search, album, and HTMX history requests. The cache does not store responses with notifications or incomplete navigation. Responses still use `Cache-Control: no-store` for browsers and proxies.

[SQLite flash messages](../../pkg/services/session/readme.md#storage-guarantees) keep their session cookie after the last notification is displayed so overlapping requests can share the same queue. An anonymous reader who still sends that cookie bypasses the cache until the cookie expires or is cleared.

The cache keeps up to 128 responses and 16 MiB of body buffers. It skips responses larger than 512 KiB. Entries last up to 30 seconds and expire when the next scheduled post goes live. Changes to current posts, pages, or the site profile clear the cache because other pages can display the changed content. See [performance checks](../performance.md#blog-response-cache) to compare cold and warm reads.
