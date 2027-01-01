package blog

import (
	"context"
	"net"
	"slices"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/pkg/util"
)

// mediaAccessRepository checks saved references against current publication state.
// References identify equivalent local URLs, including the configured public host.
type mediaAccessRepository interface {
	MediaIsPublic(ctx context.Context, references ...string) (bool, error)
	MediaInAuthorsPosts(ctx context.Context, author string, references ...string) (bool, error)
}

// publicMedia allows only references from public content or the saved site profile.
// The request host never decides whether an absolute reference belongs to this site.
func (m *module) publicMedia(ctx context.Context, id string) (bool, error) {
	references := m.mediaLookupReferences(id)
	profile := m.profile.Current()
	for _, raw := range []string{profile.ImageURL, profile.FaviconURL} {
		if ref := media.ReferenceURL(raw, "/"); ref != "" && slices.Contains(references, ref) {
			return true, nil
		}
	}
	return m.mediaAccess.MediaIsPublic(ctx, references...)
}

// mediaLookupReferences identifies local uploads without trusting request host headers.
func (m *module) mediaLookupReferences(id string) []string {
	return m.localMediaURLs(media.URL(id))
}

func (m *module) localMediaURLs(local string) []string {
	references := []string{local}
	// Root-relative references do not require a public origin. If no trusted
	// absolute address can be built, absolute references cannot grant access.
	if public, err := util.BuildPublicURL(nil, m.app.Config.HTTP, local, nil); err == nil {
		references = append(references, media.ReferenceURL(public.String(), "/"))
		defaultPort := "443"
		if public.Scheme == "http" {
			defaultPort = "80"
		}
		if public.Port() == "" || public.Port() == defaultPort {
			// Protocol-relative references inherit the site's scheme. Keep their
			// explicit default port as an equivalent lookup key.
			public.Host = net.JoinHostPort(public.Hostname(), defaultPort)
			public.Scheme = ""
			references = append(references, media.ReferenceURL(public.String(), "/"))
		}
	}
	return references
}

func (m *module) ownsMedia(ctx context.Context, id, accountID string) (bool, error) {
	metadata, err := m.mediaMetadata.GetMediaMetadata(ctx, id)
	return accountID != "" && metadata.UploadedBy == accountID, err
}

func (m *module) privateMediaForWriter(ctx context.Context, id, accountID string) (bool, error) {
	owned, err := m.ownsMedia(ctx, id, accountID)
	if err != nil {
		return false, err
	}
	if owned {
		return true, nil
	}
	return m.mediaAccess.MediaInAuthorsPosts(ctx, accountID, m.mediaLookupReferences(id)...)
}
