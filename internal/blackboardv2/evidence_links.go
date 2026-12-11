package blackboardv2

import "pentest/internal/blackboardv2grammar"

func validateRelationshipEndpoint(relation, fromType, toType, path string) error {
	rule, ok := blackboardv2grammar.Lookup(relation)
	if !ok {
		return semanticError("semantic_validation", "unsupported Blackboard v2 relationship type", path, map[string]any{"relation": relation})
	}
	if rule.Allows(fromType, toType) {
		return nil
	}
	return semanticError("semantic_validation", rule.EndpointError, path, map[string]any{
		"relation": relation, "from_type": fromType, "to_type": toType,
	})
}

func isOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
