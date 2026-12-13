# Images and photo albums

## Upload and reuse

Admins use **Media** to upload and browse images. **Browse library** beside a preview/profile image and **Choose existing image** in the Markdown toolbar reuse uploads. Posters can upload in their post editor and reuse public images or images in their own saved posts. For other file types, see [File downloads](components.md#file-downloads).

Uploads accept PNG, JPEG, or GIF, up to 8 MiB and 20 million pixels per file. The original is retained. Display and thumbnail copies have maximum edges of 2,048 and 480 pixels, without enlarging smaller images. All three count toward the site's [shared upload limit](components.md#file-downloads).

All image uploads and imported link thumbnails share the same limits. You can reuse existing images when storage is full. JPEG and PNG previews apply orientation and strip metadata. GIFs keep their animation. Animated PNG is not supported.

The blog processes one image upload at a time. An editor waits for its uploads before saving. Failed uploads do not undo successful ones.

Select an unlinked Markdown image in a post or page to enlarge it. Tap the enlarged image, choose **Collapse image**, or press Escape to return to the article. Images with a Markdown link still follow that link.

In the Content editor, click the thumbnail or picture icon beside an image's Markdown to open its size settings. **Automatic** uses the available width. **Limit height** caps the height at 65% of the viewport height and keeps the cap between 240 and 560 pixels. Under **Custom**, enter a maximum width, height, or both. Use **Preview** to check the result and **Edit Markdown** to return to the editor. The editor folds the size marker into the thumbnail and saves it with the image in Markdown, for example `{size=custom max-height=480}![Tall diagram](/images/diagram.png)`.

## Add an album

Choose **Add component → Photo album**, then **Upload** or **Library**. Removing a photo or album offers Undo and keeps the upload. Save the post or page to apply changes. Albums hold up to 50 photos, with captions up to 500 characters. See [shared component behavior](components.md).

Select a photo to preview its caption. Press Enter or click outside a caption to finish editing. If authentication or a service fails, the upload batch pauses. Retry attempts only failed or unprocessed files.

### Select library photos

Select cards, then choose **Add photos**. Selections survive searches and page changes. **Added to album** marks unavailable duplicates. At capacity, deselect a pending photo to choose another.

**Show selected** displays selections across pages. Clearing the last selection returns to browsing. Cancel or navigation away discards pending selections. Retry preserves them after a browsing error.

### Reorder photos

Choose **Reorder**, then drag or use the arrow buttons. On touch screens, drag from the grip and swipe elsewhere to scroll. With a photo focused, Left/Right move one position, Up/Down move one row, and Home/End move to the start/end. **Done** keeps the new order in the editor. **Cancel** discards it.

## View an album

Select a photo to open the viewer. Use Previous/Next, arrow keys, Home/End, or swipes to change photos. The toolbar controls captions and thumbnails. **Read full caption** opens long text. Closing restores focus and scroll position.

Zoom with its button, double-click, double-tap, mouse wheel, or pinch. Drag or use arrow keys to pan. Plus/minus adjust zoom, and `0` resets it. Panning and pinching do not change photos. Escape resets zoom before closing the viewer. Without JavaScript, cards link to individual images.

## Find images

Media and image choosers show 24 images per page. Search is literal and case-insensitive. Filenames, labels, and IDs rank first, tags second, and current or historical usage titles third. Newer uploads break ties. Usage filters distinguish current content, history-only references, and unused files. Current content includes drafts, schedules, pages, and Site Profile, but excludes unsaved editors and browser recovery copies.

Labels and comma-separated tags affect search, not URLs, alt text, access, or cleanup. Tags allow 20 values of 50 characters each. Missing files do not appear even when their metadata remains.

## Privacy and storage

New images and files are private to Admins and their uploader. Posters can also access uploads referenced by saved versions of their posts or current public content. Anonymous access requires a current public reference, such as a published post or the saved profile. Drafts, future posts, history, and pages under draft parents do not grant public access.

Access checks apply to ordinary, range, and conditional requests. Original image downloads stay private to Admins and the uploader. Duplicate uploads never transfer ownership. Previously downloaded copies cannot be recalled.

Each image is a ZIP bundle containing the original, display copy, and thumbnail. The original's hash determines its ID and URL. Do not edit bundles in place. Keep `uploadsDirectory` on persistent storage outside public roots. Startup rejects overlap with `assetsDirectory`. Back up databases and uploads together.

For unmanaged public files, set `assetsDirectory: assets` and create it. `portrait.jpg` becomes `/local-assets/portrait.jpg`. Only top-level, non-hidden files are served, without listings. These files are neither optimized nor cleaned up.

## Clean up uploads

**Media → Clean up uploads** lists unused and history-only images and files. Current references protect uploads, including drafts and schedules. Bulk deletion excludes history-only uploads. Individual deletion of a historical image shows affected versions before confirmation.

Bulk deletion rechecks references and skips newly referenced, re-uploaded, or missing files. Partial failures report deleted, skipped, and unprocessed counts.

Save editors before cleanup. Unsaved references and browser recovery copies are invisible to the server. If cleanup removes an unsaved upload, upload it again or remove the reference. Old-domain references are conservatively retained. Bundled assets, local assets, and backups are excluded.

## Reprocess existing uploads

Build `go build -o /tmp/optimize-images ./cmd/optimize-images` from the repository root. Back up uploads and stop the blog. Run `/tmp/optimize-images` from the application's configuration directory.

The optimizer preserves originals, URLs, and dates, replacing each bundle atomically. Failed files remain unchanged. Rerunning is safe. Reprocessing can change how much space the bundles use. The blog counts their new sizes when it next checks the upload limit. Legacy uploads are not served publicly until processed. See [backup and recovery](backup.md).
