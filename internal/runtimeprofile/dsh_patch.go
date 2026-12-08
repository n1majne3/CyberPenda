package runtimeprofile

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

func ParseDSHPatchEntries(raw string) ([]any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if err := ValidateOverlaySecrets(raw); err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &node); err != nil {
		return nil, err
	}
	if err := rejectDSHJavaScriptPatchValues(&node); err != nil {
		return nil, err
	}
	var doc any
	if err := node.Decode(&doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, nil
	}
	list, ok := doc.([]any)
	if !ok {
		return nil, fmt.Errorf("DSH custom config must be a YAML patch sequence")
	}
	out := make([]any, 0, len(list))
	for index, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("DSH custom patch entry %d must be an object", index+1)
		}
		_, hasInsert := entry["insert"]
		id, _ := entry["id"].(string)
		if !hasInsert && strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("DSH custom patch entry %d requires id or insert", index+1)
		}
		if err := scanDSHSecretNodes(entry); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

func rejectDSHJavaScriptPatchValues(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if node.Tag == "!!js" || node.Tag == "!js" {
		return fmt.Errorf("DSH custom config !!js expressions are not supported; project values through CyberPenda fields or environment references")
	}
	for _, child := range node.Content {
		if err := rejectDSHJavaScriptPatchValues(child); err != nil {
			return err
		}
	}
	return nil
}

func scanDSHSecretNodes(node any) error {
	switch typed := node.(type) {
	case map[string]any:
		for key, value := range typed {
			if dshSecretKeyLike(key) {
				return fmt.Errorf("custom config file key %q looks like a secret; use the API keys structured field instead", key)
			}
			if text, ok := value.(string); ok && secretValuePattern.MatchString(text) {
				return fmt.Errorf("custom config file contains a secret-shaped value; use the structured credential channels instead")
			}
			if err := scanDSHSecretNodes(value); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range typed {
			if err := scanDSHSecretNodes(item); err != nil {
				return err
			}
		}
	}
	return nil
}

func dshSecretKeyLike(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(strings.TrimSpace(key)))
	for _, suffix := range []string{"secret", "password", "token", "apikey"} {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}
	return normalized == "auth" || normalized == "authorization"
}
