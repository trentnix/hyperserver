# Content components

Choose **Add component** in the Content toolbar. Fill in the settings and choose **Done** to insert at the cursor. With no cursor, the component goes at the end. Save the post or page to keep your edits.

Drag the **Move** handle or choose **Move** and use **Up** and **Down**. Undo and Redo cover additions, moves and removals. Removing a component keeps its uploads. Components appear in [browser recovery](content.md#unsaved-writing) and [saved versions](content.md#saved-versions).

| Component | Content |
| --- | --- |
| [Photo album](media.md#add-an-album) | Up to 50 photos with captions and a full-screen viewer. |
| [File downloads](#file-downloads) | Up to 20 PDF, ZIP, UTF-8 text, or MP3 attachments. |
| [PDF viewer](#pdf-viewer) | One PDF in the browser's viewer or a page-by-page presentation. |
| [Audio](#audio) | One MP3 with an optional transcript. |
| [Event](#event) | An all-day or timed event with an optional location and details link. |
| [Image comparison](#image-comparison) | Two images with a draggable divider. |
| [Expandable details](#expandable-details) | A titled section readers can open inline. |
| [Callout](#callout) | A highlighted Markdown note. |
| [Timeline](#timeline) | Dated milestones in chronological order. |
| [Table of Contents](#table-of-contents) | Jump links to headings in the content. |
| [Link preview](#link-preview) | An editable card linking to another site. |
| [Action link](#action-link) | A button with a label you write and a destination URL. |
| [Video](#video) | A YouTube or Vimeo player. |
| [Embed](#embed) | An interactive page or widget from an approved site. |
| [Social media](social-posts.md) | A public post, with its platform detected from the URL. |
| [Related content](#related-content) | An ordered list of links to posts and pages. |

[Series](content.md#series) provide shared navigation across member posts and are managed separately. See [developing components](component-development.md) for implementation details.

## File downloads

Use **Upload** or **Library** to attach up to 20 files. Edit display names and descriptions and arrange files with the arrows. Downloads keep their original filenames. Retry processes only failed or unfinished uploads.

- Each `.pdf`, `.zip`, `.txt` or `.mp3` file can be up to 32 MiB. Text must be UTF-8. Files are checked for format but receive no malware scan.
- Allow at least 34 MiB at the reverse proxy for `/post/files/upload` to cover multipart overhead.
- Images and files share a 1 GiB default quota. Check usage in **Media**. To change it, set `fileStorageLimitMiB` to a positive integer in `modules/blog/config.yaml` and restart. Lowering the limit keeps existing files.

PDF and audio components can reuse these uploads. All follow the same [access and cleanup rules](media.md#privacy-and-storage). Hiding a download link still allows readers to save the file.

## PDF viewer

Upload a PDF or select one from the library. Replacing it preserves the display name, description and settings. Search matches the name and description only.

The default uses the browser’s PDF viewer. **Presentation mode** shows one page at a time. Focus it to use Left/Right, Page Up/Down or Home/End. If the presentation fails, readers can still open the PDF.

## Audio

Choose an MP3 and optionally add a title, description and searchable Markdown transcript. Playback starts when the reader presses Play. Replacing the recording keeps its details. Use standard constant or variable bitrates. Free-format MP3s are unsupported.

## Event

Enter a name and start date. For **All day**, an end date includes that entire day.

For a timed event, enter a start time and check the [site time zone](content.md#posts). An end time alone means the same day. For a later day, supply both end date and time. If a clock change repeats a time, enter it in UTC.

Add a location, map link, event website or image. **Add to calendar** downloads an `.ics` file with the current details. Later edits won’t update that copy. If a time zone change invalidates the saved time, edit it to restore calendar downloads.

## Image comparison

Choose **Before & after** and select two different [images](media.md#upload-and-reuse). Matching framing works best. Both fit a 4:3 frame without cropping. Edit the labels and add image descriptions for alt text.

Readers can drag the divider or focus it and use arrow keys or Home/End. Without JavaScript, both images appear side by side.

## Expandable details

Enter a title and Markdown body of up to 20,000 characters. Readers can expand the title to see the body. RSS includes the full text.

## Callout

Write a Markdown note with an optional heading. Choose Parchment, Slate, Caution or Success. Make warnings clear in the text as well as the color.

## Timeline

Add up to 20 milestones with a title, date and optional Markdown details. Use a year (`2025`), month (`2025-10`) or day (`2025-10-18`). Earlier dates appear first. A year precedes its months and a month precedes its days. Ties keep your order.

## Table of Contents

Choose heading levels (H2 and H3 by default). The outline appears when at least two body headings match. On ultrawide screens, the first outline can appear beside the content. Pages with **Preview blocks** keep it inline.

## Link preview

Enter an HTTP or HTTPS URL and choose **Fetch preview**. Edit the title, description, site name or image. For pages that require login or JavaScript, enter details yourself. If the thumbnail exceeds [image limits](media.md#upload-and-reuse), you can still use the text.

Readers see the saved card. Its destination always comes from your URL. Hiding an image keeps its reference. Remove it to release the reference.

Link and video lookups share a limit of ten requests per author per minute and two simultaneous requests per blog.

## Action link

Enter a **Button label** and **Destination URL**. Site paths such as `/page/projects` open in the same tab. Full HTTP or HTTPS URLs open in a new tab.

## Video

Paste a YouTube or Vimeo link. **Fetch details** imports editable text. You can also write a title and caption yourself.

- YouTube accepts watch, `youtu.be`, Shorts, live and embed links.
- Vimeo accepts ordinary, unlisted and player links. Keep the privacy hash for unlisted videos.
- Use YouTube `t` or `start`, or Vimeo `#t=`, for a start time in seconds or a duration such as `1m30s`. The maximum is seven days.

The player contacts the provider as it approaches the viewport, before the reader presses Play. Autoplay is off. Saving does not check whether the provider allows embedding.

## Embed

Enter an HTTPS embed URL and a descriptive title. Add up to 2,000 characters of Markdown and choose **Preview embed**.

The blog displays a link unless the site’s exact HTTPS origin appears in `embedOrigins` in `modules/blog/config.yaml`. The list starts empty. Add trusted origins such as `https://charts.example.com` and restart. The provider must support sandboxed frames.

## Related content

Search by title or exact slug and choose up to 12 posts or pages. Arrange them with the arrows. Authors can select public content and private posts they can edit. Admins can also select private pages.

Readers see current titles and links for public selections only. An item hidden by a draft, schedule or draft parent returns to its place when public again. If no selection is public, the component disappears.
