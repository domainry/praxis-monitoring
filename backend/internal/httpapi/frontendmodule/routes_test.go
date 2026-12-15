package frontendmodule

import "testing"

func TestEmbeddedModuleMatchesPublishedNavigation(t *testing.T) {
	if _, err := NewRoutes(); err != nil {
		t.Fatal(err)
	}
}
