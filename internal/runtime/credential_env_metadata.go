package runtime

import "strings"

const CredentialEnvNamesMetadataEnv = "CYBERPENDA_CREDENTIAL_ENV_NAMES"

func EncodeCredentialEnvNames(names []string) string {
	clean := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && !strings.ContainsAny(name, ",\n\r") {
			clean = append(clean, name)
		}
	}
	return strings.Join(clean, ",")
}

func DecodeCredentialEnvNames(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
