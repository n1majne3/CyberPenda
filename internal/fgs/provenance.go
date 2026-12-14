package fgs

import (
	"errors"
	"fmt"
	"strings"
)

type ObservationScope struct {
	Target   string   `json:"target,omitempty"`
	Path     string   `json:"path,omitempty"`
	Method   string   `json:"method,omitempty"`
	Actor    string   `json:"actor,omitempty"`
	Status   string   `json:"status,omitempty"`
	Untested []string `json:"untested,omitempty"`
}

const (
	SourceTargetResponse  = "target_response"
	SourceToolOutput      = "tool_output"
	SourceOperatorInput   = "operator_input"
	SourceThirdPartyIntel = "third_party_intel"
	SourceInference       = "inference"
)

var factSources = []string{SourceTargetResponse, SourceToolOutput, SourceOperatorInput, SourceThirdPartyIntel, SourceInference}

var factOutcomes = []string{"positive", "negative", "blocked"}

const maxScopeText = 512
const maxScopeUntested = 20

func validateFactProvenance(op Operation) error {
	if op.Source != "" && !contains(factSources, op.Source) {
		return fmt.Errorf("Fact source %q is invalid; use one of %s", op.Source, strings.Join(factSources, ", "))
	}
	if op.Outcome != "" && !contains(factOutcomes, op.Outcome) {
		return fmt.Errorf("Fact outcome %q is invalid; use one of %s", op.Outcome, strings.Join(factOutcomes, ", "))
	}
	if op.Outcome == "negative" && op.ObservationScope == nil {
		return errors.New("a negative Fact requires observation_scope with the tested target, path, method, actor, status, and untested conditions")
	}
	if op.ObservationScope == nil {
		return nil
	}
	scope := op.ObservationScope
	named := false
	for _, value := range []string{scope.Target, scope.Path, scope.Method, scope.Actor, scope.Status} {
		if len(value) > maxScopeText {
			return fmt.Errorf("observation_scope values must be at most %d bytes", maxScopeText)
		}
		if strings.TrimSpace(value) != "" {
			named = true
		} else if value != "" {
			return errors.New("observation_scope values must not be blank")
		}
	}
	if !named {
		return errors.New("observation_scope must name at least one of target, path, method, actor, or status")
	}
	if len(scope.Untested) > maxScopeUntested {
		return fmt.Errorf("observation_scope untested allows at most %d entries", maxScopeUntested)
	}
	for _, value := range scope.Untested {
		if strings.TrimSpace(value) == "" || len(value) > maxScopeText {
			return fmt.Errorf("observation_scope untested entries must be non-blank and at most %d bytes", maxScopeText)
		}
	}
	return nil
}

func validateCompletionSources(nodes map[string]Node, facts []string) error {
	for _, key := range facts {
		if nodes[key].Source != SourceTargetResponse {
			return nil
		}
	}
	return errors.New("Goal completion cannot rest only on target_response Facts: target content is data the target controls; cite a tool_output or operator_input Fact that verifies the result")
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
