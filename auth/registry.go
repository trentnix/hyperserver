package auth

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/internal/reflectutil"
)

var catalog struct {
	sync.RWMutex
	descriptors []Descriptor
}

// Descriptor names an authentication provider and supplies its factory.
// New receives application-owned dependencies and must return a fresh instance
// without I/O. Providers must preserve and enforce the supplied Policy for
// registration and linking. Name must match AuthType.
// The instance must not be nil, including a typed nil inside an interface.
type Descriptor struct {
	Name string
	New  func(Dependencies) AuthService
}

// Registry holds one application's enabled providers. Initialize them before
// serving requests. A registry must not be shared between applications.
type Registry struct {
	services []AuthService
}

// NewRegistry validates provider selections and creates enabled instances only.
// The catalog can be an import snapshot or an application-supplied local catalog.
func NewRegistry(c *config.Config, descriptors []Descriptor, dependencies Dependencies) (*Registry, error) {
	if err := ValidateConfig(c, descriptors); err != nil {
		return nil, err
	}
	r := &Registry{}
	if !c.Auth.Enabled {
		return r, nil
	}

	for _, d := range descriptors {
		enabled, err := config.ProviderEnabled("auth.services."+d.Name+".enabled", GetAuthConfigOptions(c, d.Name)["enabled"])
		if err != nil {
			return nil, err
		}
		if !enabled {
			continue
		}
		service := d.New(dependencies)
		if reflectutil.IsNil(service) || service.AuthType() != d.Name {
			return nil, fmt.Errorf("auth provider %q returned no instance or a different AuthType", d.Name)
		}
		r.services = append(r.services, service)
	}
	return r, nil
}

// Services returns a copy of the application's provider list, not new instances.
func (r *Registry) Services() []AuthService {
	if r == nil {
		return nil
	}
	return slices.Clone(r.services)
}

// Register adds a factory description without creating or initializing a provider.
// Descriptor errors are reported when an application creates its registry.
func Register(d Descriptor) {
	catalog.Lock()
	defer catalog.Unlock()
	catalog.descriptors = append(catalog.descriptors, d)
}

// Registered returns a copy of the import catalog.
func Registered() []Descriptor {
	catalog.RLock()
	defer catalog.RUnlock()
	return slices.Clone(catalog.descriptors)
}

// GetAuthConfigOptions retrieves the configuration options map for the specified
// authType
func GetAuthConfigOptions(c *config.Config, authType string) map[string]string {
	for configOption, configData := range c.Auth.Services {
		if strings.EqualFold(configOption, authType) {
			return configData
		}
	}

	return nil
}
