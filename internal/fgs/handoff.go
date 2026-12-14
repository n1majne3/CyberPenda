package fgs

import (
	"errors"
	"fmt"
	"strings"
)

type Handoff struct {
	Target         string   `json:"target"`
	Scope          string   `json:"scope"`
	DoNotRepeat    []string `json:"do_not_repeat,omitempty"`
	ExpectedOutput string   `json:"expected_output"`
}

const maxHandoffText = 2048
const maxHandoffExclusions = 50

func validateStepHandoff(step Node, dispatched bool) error {
	if step.Handoff == nil {
		if dispatched {
			return errors.New("dispatched Step with executor requires handoff with target, scope, and expected_output")
		}
		return nil
	}
	h := step.Handoff
	for _, field := range []struct {
		name  string
		value string
	}{
		{"target", h.Target},
		{"scope", h.Scope},
		{"expected_output", h.ExpectedOutput},
	} {
		if strings.TrimSpace(field.value) == "" || len(field.value) > maxHandoffText {
			return fmt.Errorf("handoff %s must be non-blank and at most %d bytes", field.name, maxHandoffText)
		}
	}
	if len(h.DoNotRepeat) > maxHandoffExclusions {
		return fmt.Errorf("handoff do_not_repeat allows at most %d entries", maxHandoffExclusions)
	}
	for _, item := range h.DoNotRepeat {
		if strings.TrimSpace(item) == "" || len(item) > maxScopeText {
			return fmt.Errorf("handoff do_not_repeat entries must be non-blank and at most %d bytes", maxScopeText)
		}
	}
	return nil
}
