package cmd

import (
	"os"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi/contract"
)

// TestMain is the package's one place for test-binary setup.
func TestMain(m *testing.M) {
	enableUnreleasedCapabilitiesForTests()
	os.Exit(m.Run())
}

// enableUnreleasedCapabilitiesForTests lets the test binary use the V2 APIs
// the SDK refuses until they're released, as the SDK's own tests do. It
// affects only the test binary, not the conjur command. Tests of the refusal
// clear it with t.Setenv.
func enableUnreleasedCapabilitiesForTests() {
	os.Setenv(contract.UnreleasedOverrideEnvVar, "true")
}
