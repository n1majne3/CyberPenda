package daemon

import (
	"testing"

	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
)

func TestProviderSessionCredentialMetadataIncludesOpaquePiCredentialNames(t *testing.T) {
	names := []string{"OPAQUE_CUSTOM_CREDENTIAL"}
	env := providerSessionNonSecretEnv(runtimeprofile.ProviderPi, names)
	if env[runtime.CredentialEnvNamesMetadataEnv] != runtime.EncodeCredentialEnvNames(names) {
		t.Fatalf("Pi credential metadata = %#v", env)
	}
	bridgeEnv := providerSessionBridgeEnv(runtimeprofile.ProviderPi, ProviderSessionLaunchFacts{CredentialEnvNames: names})
	if bridgeEnv[runtime.CredentialEnvNamesMetadataEnv] != runtime.EncodeCredentialEnvNames(names) {
		t.Fatalf("Pi bridge credential metadata = %#v", bridgeEnv)
	}
}
