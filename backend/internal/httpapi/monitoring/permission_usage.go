package monitoring

import (
	"errors"
	"net/http"

	"github.com/domainry/domainry-foundation/action"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
)

func NewPermissionUsageRoutes(verifier *serviceidentity.Verifier, catalogTenant string) (http.Handler, error) {
	registry := action.NewRegistry()
	// Reuse the policy table that enforces each permission at the HTTP boundary.
	definitions := PermissionDefinitions()
	for _, definition := range definitions {
		for _, policy := range managementPolicies {
			if policy.Capability != definition.PermissionKey {
				continue
			}
			usage := serviceidentity.PermissionAction(PermissionSourceOwner, definition, string(policy.Method), policy.PathPattern, string(policy.Method) != http.MethodGet)
			if err := registry.Register(usage); err != nil {
				return nil, err
			}
			break
		}
	}
	if err := registry.Freeze(); err != nil {
		return nil, err
	}
	if len(registry.Definitions()) != len(definitions) {
		return nil, errors.New("Monitoring permission has no executable usage")
	}
	return serviceidentity.NewPermissionUsageHandler(verifier, registry, Audience, catalogTenant)
}
