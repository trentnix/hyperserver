# Developing content components

A blog component defines how authors edit content, how it’s saved and how readers see it. Components live in the Markdown revision for each post or page.

## Add a component

1. Add a definition and content type beside the component implementation. See [audio](../../modules/blog/internal/components/audio.go) for an example.
2. Add its editor and picker icon under `modules/blog/templates/components/`. Add its script under `modules/blog/static/js/`.
3. Add the definition to `defaultCatalog` in the [component catalog](../../modules/blog/internal/components/catalog.go).
4. Add validation, reader, and browser tests for its behavior.

The definition supplies the kind, form field, JSON key, editor template, icon, script, parser, renderer and empty-component error. The catalog generates `/assets/js/component-editors.js` and prepares templates.

Add optional hooks only where needed.

| Hook | Use |
| --- | --- |
| `Decode` | Read stored content that differs from editor input. |
| `EditorData` | Supply additional template data. |
| `FeedRenderer` | Render RSS differently from the reader view. |
| `TransformDocument` | Inspect the surrounding Markdown, as Table of Contents does for headings. |

## Content contract

Reject unsupported fields, invalid input and empty components on save. Escape authored text and keep raw HTML disabled.

| Method | Return |
| --- | --- |
| `Empty` | Whether the component lacks content. |
| `EditorSource` | The editable source for saved content. |
| `SearchText` | Human-readable text for body search. |
| `Media` | Every referenced upload, including hidden images and playback files. Include `Bytes` when size must be verified. |
| `Node` | The Goldmark node for the reader renderer. |

For [related content](components.md#related-content), supply `RelatedReferences`. The application resolves public titles and URLs at render time. Enforce current visibility and [media access](media.md#privacy-and-storage) in reader pages, feeds and historical previews.

## Editor contract

Use `initializeComponentPanels` for existing and newly added instances. Call `registerComponent` with snapshot, clear, restore, focus, normalization and label callbacks. Scope selectors to the panel and use shared ID helpers so repeated components work independently.

Use HTMX for server-rendered pickers, previews and validation. Keep unsaved edits and drag interactions local. Preserve edits made while a lookup is pending.

The shared controller handles placement, removal, Undo, field errors and draft recovery. Avoid adding type switches there. See [TestComponentCatalogExtension](../../modules/blog/internal/components/catalog_test.go) for a local component. Test repeated instances, invalid input, recovery, history and narrow screens.

## Saved formats

The final top-level `post-components` fence stores versioned JSON. Version 4 supports repeated instances with IDs such as `kind:<32 lowercase hex digits>`. Each placement marker references the instance ID. Unplaced components render at the end in list order.

Older records can use the component kind as their ID, as in `<!-- hyperserver:component photo-album -->`. Use `AliasFor` to share an editor while keeping existing payload keys. This lets older [social posts](../../modules/blog/internal/components/social_post.go) appear alongside new ones. Preserve unsupported versions as source and require correction before saving.
