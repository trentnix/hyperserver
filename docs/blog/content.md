# Writing and site content

## Posts

Open **Posts → New post**. Enter a title and write in Markdown. Raw HTML is disabled. Choose **Preview** to check the result. See [Publish a post](readme.md#publish-a-post) for a walkthrough.

| Choose | What happens when you save |
| --- | --- |
| **Draft** | The post stays private. A public post goes offline. A scheduled post loses its schedule. |
| **Publish** | The post goes live immediately. A previously published draft keeps its original publication date. |
| **Schedule** | The post goes live at the selected date and time. To reschedule a public post, save it as a draft first. This takes it offline. |

Check the site time zone before scheduling. The default is UTC. Set `timeZone` in `modules/blog/config.yaml` to an IANA name such as `America/Chicago` and restart. This changes displayed dates and defaults for new events. Existing schedules keep their publication time. Keep the server clock accurate.

### Import Markdown

In a new post choose **Import** (under **More** on phones). Select a UTF-8 Markdown file up to 256 KiB. If it references local images, select a folder containing the file and exactly those PNG, JPEG or GIF images. Use relative paths. Remove component data and placement markers first.

**Open draft** replaces the body, components and publication settings after confirmation. Review and **Save draft**. Completed uploads remain in storage even if you cancel or import fails.

## Series

Use **Series** in the post editor to create or find a series and arrange up to 100 posts. Find posts by title or exact slug. Each post belongs to at most one series. Readers see published members in order with previous and next links.

Save the post to apply series changes. If someone else changed the series, reload it using the recovery link to keep your post edits. Restoring a post revision leaves series membership unchanged. Removing the last member deletes the series.

## Slugs and tags

Leave the slug blank to generate it from the title. Custom slugs allow up to 120 lowercase ASCII letters, digits and hyphens. Each must be unique within posts or pages. Changing a title preserves the slug. **Changing a slug breaks old links.**

Tags help search. Enter up to 20 comma-separated tags of 50 characters each.

## Pages

Use **More → New subpage** to create a child page. A parent can show its children as a list or preview blocks, or hide previews. For a project gallery, use preview blocks on Projects.

Slugs `about` and `projects` use `/about` and `/projects`. Other pages use `/page/{slug}`. Navigation lists published top-level pages and their immediate children. Lower display orders come first, then recent updates. Deeper pages remain reachable through links.

Draft parents hide all descendants from visitors. Move or delete children before deleting their parent. Pages stay out of RSS and Recent Posts.

## Site Profile

Admins can edit the site name, bio, portrait, favicon, theme and default appearance. **Preview theme** applies the selection in a new tab until you exit preview. **Save profile** applies it to the site. Readers can override light or dark mode in their browsers.

Use a PNG for an uploaded favicon. See [images](media.md) for local files and privacy. The administrator email comes from configuration.

## Saved versions

Open **History** from the management list, **More** or Site Profile once a second version exists.

- **Edit this version** opens a copy for editing.
- **Restore this version** immediately creates a new version. It preserves intervening history, the current slug, publication state, schedule and page placement.

If another tab saved first, open the current editor separately to compare changes. Replace missing images before restoring. You can delete older versions individually. Deleting a post or page removes its entire history.

## Unsaved writing

With JavaScript enabled, post and page editors keep browser recovery copies by account, editor and tab. Reopen the editor and choose **Restore copy** or **Discard copy**. Saving clears this editor’s copy and the restored copy.

**Copies remain after logout.** They expire after seven days and are unencrypted, local to that browser and excluded from backups. Use a private browser profile on shared devices. Save before clearing browser data. Site Profile and sign-in forms have no recovery copies.

## Reader navigation and sharing

**All Posts** groups published posts by month, 30 per page. In `modules/blog/config.yaml`, set `recentPostCount` to a positive number and `rssPostLimit` to the number of full posts to include in RSS (default 50, `0` for all). Restart to apply changes.

`/search` matches literal phrases in public titles, tags, summaries and Markdown, in that order. It shows up to 50 results. See [search performance](../performance.md#blog-search).

Set `http.publicOrigin` for canonical and sharing URLs. Shared links use the preview image, first suitable content image or site portrait, in that order. Private content omits sharing metadata. `/robots.txt` advertises `/sitemap.xml`, which lists public content.

## Public response cache

Set `cachePublicResponses: true` in `modules/blog/config.yaml` and restart to cache anonymous home, post, page and archive responses in memory. **Leave it off if you personalize responses for anonymous visitors.**

Full pages and HTMX fragments have separate entries. Cookies, credentials, cache directives and history restores bypass the cache. A [flash session cookie](../../pkg/services/session/readme.md#storage-guarantees) can persist after the last message. Browsers and proxies still receive `Cache-Control: no-store`.

Entries expire within 30 seconds or when a scheduled post goes live. Content and profile changes clear the cache. See [performance checks](../performance.md#blog-response-cache).
