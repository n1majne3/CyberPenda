package runtimeprofile

import (
	"fmt"
	"strings"
)

type ReasoningEffort string

const (
	ReasoningEffortLow    ReasoningEffort = "low"
	ReasoningEffortMedium ReasoningEffort = "medium"
	ReasoningEffortHigh   ReasoningEffort = "high"
	ReasoningEffortXHigh  ReasoningEffort = "xhigh"
	ReasoningEffortMax    ReasoningEffort = "max"
)

var ErrInvalidReasoningEffort = fmt.Errorf("reasoning effort must be one of low, medium, high, xhigh, max")

var reasoningEfforts = map[ReasoningEffort]bool{
	ReasoningEffortLow:    true,
	ReasoningEffortMedium: true,
	ReasoningEffortHigh:   true,
	ReasoningEffortXHigh:  true,
	ReasoningEffortMax:    true,
}

func NormalizeReasoningEffort(value string) (ReasoningEffort, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ReasoningEffortHigh, nil
	}
	effort := ReasoningEffort(trimmed)
	if !reasoningEfforts[effort] {
		return "", fmt.Errorf("%w: %q", ErrInvalidReasoningEffort, trimmed)
	}
	return effort, nil
}

func ResolveRequestedReasoningEffortForProvider(provider Provider, turnSelection, launchOverride, profileDefault string) (ReasoningEffort, error) {
	for _, candidate := range []string{turnSelection, launchOverride, profileDefault} {
		if strings.TrimSpace(candidate) != "" {
			return ResolveRequestedReasoningEffort(turnSelection, launchOverride, profileDefault)
		}
	}
	if provider == ProviderDSH {
		return "", nil
	}
	return ReasoningEffortHigh, nil
}

func ResolveRequestedReasoningEffort(turnSelection, launchOverride, profileDefault string) (ReasoningEffort, error) {
	for _, candidate := range []string{turnSelection, launchOverride, profileDefault} {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}
		effort, err := NormalizeReasoningEffort(trimmed)
		if err != nil {
			return "", err
		}
		return effort, nil
	}
	return ReasoningEffortHigh, nil
}
