# Social media

Choose **Add component → Social media** and paste a public post URL. For a shortened link, open it and copy the full destination. No API credentials are required.

Add an optional description and [screenshot](media.md#upload-and-reuse) for readers who cannot load the post. Descriptions allow 1,000 characters and URLs allow 2,048 bytes.

## Supported links

| Platform | Accepted links and limits |
| --- | --- |
| X | `https://x.com/{username}/status/{post-ID}`. Legacy `twitter.com` and photo/video share links work. |
| Bluesky | `https://bsky.app/profile/{handle-or-DID}/post/{record-key}`. Direct DID links support `did:plc`. Other accounts can use handle links. |
| Threads | `https://www.threads.com/@{username}/post/{code}` or `/t/{code}`. Legacy `threads.net` works. |
| Facebook | Public `/posts/` links, or `permalink.php`/`story.php` with `story_fbid` and `id`. Mobile links work. |
| Reddit | `https://www.reddit.com/r/{community}/comments/{post-ID}/{title}/`, including full comment permalinks and Unicode title slugs. |
| Mastodon | HTTPS public DNS host with `/@{username}/{post-ID}` or `/users/{username}/statuses/{post-ID}`. |
| Instagram | `https://www.instagram.com/p/{code}/`, `/reel/{code}/`, or `/tv/{code}/`. Stories and profiles do not work. |
| LinkedIn | `/feed/update/urn:li:activity:{post-ID}`, equivalent `share`/`ugcPost` links, or `/posts/{slug}-activity-{post-ID}-{suffix}`. LinkedIn decides which posts permit embedding. |
| TikTok | `https://www.tiktok.com/@{username}/video/{post-ID}` or `/photo/{post-ID}`. |

## Loading and fallbacks

As a post approaches the viewport, the reader’s browser contacts the provider. Saving makes no provider requests. A valid link can still lead to a private, deleted or restricted post.

If loading fails, readers can retry or open the original. Without JavaScript, in feeds and in historical previews, readers see the description, screenshot and link. The blog does not archive the original post.
