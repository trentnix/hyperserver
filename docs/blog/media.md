# Images and photo albums

## Upload and reuse

Admins manage images in **Media**. Posters can upload in the post editor and reuse public images or images in their own saved posts. Choose **Browse library** for a preview or profile image, or **Choose existing image** in the Markdown toolbar. See [File downloads](components.md#file-downloads) for attachments.

- Upload PNG, JPEG or GIF files up to 8 MiB and 20 million pixels each. Imported link thumbnails have the same limits. Animated GIFs work. Animated PNGs are unsupported.
- The original, display copy and thumbnail count toward the [shared quota](components.md#file-downloads). You can reuse images when storage is full.
- Click the thumbnail beside an image’s Markdown to choose automatic sizing, a height limit or custom maximum dimensions.

## Add an album

Choose **Add component → Photo album**, then **Upload** or **Library**. Albums hold up to 50 photos with captions up to 500 characters. Save the post or page to apply changes. Removing photos keeps the uploads.

### Select library photos

Selections survive searches and page changes. Use **Show selected** to review them, then **Add photos**. If an upload batch pauses, Retry processes only failed or unfinished files.

### Reorder photos

Choose **Reorder**. Drag the grip or use arrow buttons. With a photo focused, Left/Right moves one position, Up/Down moves one row and Home/End moves to either end. Choose **Done** to keep the order.

## View an album

Select a photo and use arrow keys or swipes to browse. Pinch, double-tap or use plus/minus to zoom. When zoomed, drag or use arrow keys to pan. Escape resets zoom before closing. Without JavaScript, each card links to its image.

## Find images

Search matches filenames, labels and IDs first, then tags and titles of current or historical uses. Filter by current, history-only or unused images. Labels and tags have no effect on alt text, URLs or access.

## Privacy and storage

Admins and uploaders can access new files and original images. Posters can also access media referenced by saved versions of their posts. Public access requires a current public reference, such as a published post or saved profile. **Original image downloads stay private.** Duplicate uploads preserve ownership.

Keep `uploadsDirectory` on persistent storage outside public roots and separate from `assetsDirectory`. Back up uploads with the database. Never edit image ZIP bundles in place.

For unmanaged public files, set `assetsDirectory: assets` and create that directory. A top-level `portrait.jpg` becomes `/local-assets/portrait.jpg`. The blog skips hidden files and subdirectories.

## Clean up uploads

**Save open editors first.** Cleanup cannot see unsaved references or browser recovery copies.

**Media → Clean up uploads** lists unused and history-only files. Drafts and scheduled posts protect uploads. Bulk deletion skips history-only files. Before deleting an individual historical image, review the affected versions.

## Reprocess existing uploads

Build the optimizer from the repository root.

```sh
go build -o "$HOME/optimize-images" ./cmd/optimize-images
```

Stop the blog and [back up](backup.md) its data. Run `"$HOME/optimize-images"` from the directory containing the main `config.yaml`. The optimizer preserves originals, URLs and dates. Failed files remain unchanged. Rerunning is safe. Check storage usage afterward.
