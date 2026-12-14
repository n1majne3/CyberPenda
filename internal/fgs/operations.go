package fgs

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

func applyOperation(nodes map[string]Node, op Operation) (Node, error) {
	n, exists := nodes[op.Key]
	if err := validateOperation(op); err != nil {
		return n, err
	}
	switch op.Op {
	case "goal.create":
		if exists {
			if n.Type == "goal" {
				return n, fmt.Errorf("Goal %q already exists (state %q); choose a new key or update the existing Goal", op.Key, n.State)
			}
			return n, fmt.Errorf("key %q already exists as %s; choose a new key", op.Key, n.Type)
		}
		if op.Key == "" || op.Title == "" || op.SuccessCriteria == "" {
			return n, errors.New("Goal requires a new key, title, and success criteria")
		}
		if op.ParentGoal != "" && nodes[op.ParentGoal].Type != "goal" {
			return n, errors.New("parent Goal does not exist")
		}
		return Node{Key: op.Key, Type: "goal", Title: op.Title, SuccessCriteria: op.SuccessCriteria, State: "open", ParentGoal: op.ParentGoal}, nil
	case "step.create":
		if exists {
			if n.Type == "step" {
				return n, fmt.Errorf("Step %q already exists (state %q); choose a new key or update the existing Step", op.Key, n.State)
			}
			return n, fmt.Errorf("key %q already exists as %s; choose a new key", op.Key, n.Type)
		}
		if op.Key == "" || op.Action == "" || nodes[op.Goal].Type != "goal" {
			return n, errors.New("Step requires a new key, action, and Goal")
		}
		for _, f := range op.Inputs {
			if nodes[f].Type != "fact" {
				return n, errors.New("Step input must be an existing Fact")
			}
		}
		for _, step := range op.After {
			if nodes[step].Type != "step" {
				return n, errors.New("Step dependency does not exist")
			}
		}
		created := Node{Key: op.Key, Type: "step", Goal: op.Goal, Action: op.Action, State: "open", Inputs: op.Inputs, After: op.After, Priority: op.Priority, Executor: op.Executor, Handoff: op.Handoff}
		if err := validateStepHandoff(created, op.Executor != ""); err != nil {
			return n, err
		}
		return created, nil
	case "fact.append":
		if exists {
			if n.Type == "fact" {
				return n, fmt.Errorf("Fact %q already exists; choose a new key or append a correcting Fact", op.Key)
			}
			return n, fmt.Errorf("key %q already exists as %s; choose a new key", op.Key, n.Type)
		}
		if op.Key == "" || op.Summary == "" || nodes[op.Step].Type != "step" {
			return n, errors.New("Fact requires a new key, summary, and producing Step")
		}
		if op.Corrects != "" && nodes[op.Corrects].Type != "fact" {
			return n, errors.New("corrected Fact does not exist")
		}
		if err := validateFactProvenance(op); err != nil {
			return n, err
		}
		return Node{Key: op.Key, Type: "fact", Step: op.Step, Summary: op.Summary, Body: op.Body, Corrects: op.Corrects, DataRefs: op.DataRefs, Source: op.Source, Outcome: op.Outcome, ObservationScope: op.ObservationScope}, nil
	case "step.transition":
		if n.Type != "step" {
			return n, fmt.Errorf("Step %q does not exist", op.Key)
		}
		if n.State != op.From {
			return n, fmt.Errorf("Step %q is %q, but from is %q; use the current state for from", n.Key, n.State, op.From)
		}
		if !stepTransition(op.From, op.To) {
			return n, errors.New("invalid Step state transition; retry a terminal Step with a new Step")
		}
		if (op.To == "blocked" || op.To == "cancelled") && op.Reason == "" {
			return n, errors.New("Step state requires a reason")
		}
		if op.To == "done" && len(op.Outputs) == 0 {
			return n, errors.New("Step completion requires current state and output Facts")
		}
		for _, f := range op.Outputs {
			if nodes[f].Type != "fact" {
				return n, fmt.Errorf("output Fact %q does not exist; append the Fact before the Step transition in the operations array", f)
			}
			if nodes[f].Step != n.Key {
				return n, fmt.Errorf("output Fact %q belongs to Step %q, not Step %q", f, nodes[f].Step, n.Key)
			}
		}
		if op.Handoff != nil && op.To != "running" {
			return n, errors.New("handoff is allowed only on step.create or a transition to running")
		}
		n.State = op.To
		n.Outputs = op.Outputs
		n.Reason = op.Reason
		if op.Executor != "" {
			n.Executor = op.Executor
		}
		if op.Handoff != nil {
			n.Handoff = op.Handoff
		}
		if err := validateStepHandoff(n, op.To == "running" && op.Executor != ""); err != nil {
			return n, err
		}
		return n, nil
	case "goal.transition":
		if n.Type != "goal" {
			return n, fmt.Errorf("Goal %q does not exist", op.Key)
		}
		if n.State != op.From {
			return n, fmt.Errorf("Goal %q is %q, but from is %q; use the current state for from", n.Key, n.State, op.From)
		}
		if (op.From == "done" || op.From == "abandoned") && op.To == "open" && op.Reason != "" {
			n.State = "open"
			n.Reason = op.Reason
			n.Facts = nil
			n.Summary = ""
			return n, nil
		}
		if op.From != "open" && op.From != "active" {
			return n, errors.New("invalid Goal transition")
		}
		if op.From == "open" && op.To == "active" {
			n.State = "active"
			return n, nil
		}
		if op.To == "abandoned" && op.Reason != "" {
			n.State = op.To
			n.Reason = op.Reason
			return n, nil
		}
		if op.To != "done" || len(op.Facts) == 0 || op.Summary == "" {
			return n, errors.New("Goal completion requires current state, Facts, and summary")
		}
		for _, f := range op.Facts {
			if nodes[f].Type != "fact" || !underGoal(nodes, nodes[nodes[f].Step].Goal, n.Key) {
				return n, errors.New("completion Fact belongs to another Goal")
			}
		}
		if err := validateCompletionSources(nodes, op.Facts); err != nil {
			return n, err
		}
		for _, step := range nodes {
			if step.Goal == n.Key && step.State != "done" && step.State != "cancelled" {
				return n, errors.New("Goal has unfinished Steps")
			}
		}
		n.State = op.To
		n.Facts = op.Facts
		n.Summary = op.Summary
		return n, nil
	case "goal.describe", "step.describe":
		if (op.Op == "goal.describe" && n.Type != "goal") || (op.Op == "step.describe" && n.Type != "step") {
			return n, errors.New("description node type does not match")
		}
		fields := map[string]*string{}
		if n.Type == "goal" {
			fields["title"] = &n.Title
			fields["success_criteria"] = &n.SuccessCriteria
		} else {
			fields["action"] = &n.Action
			fields["priority"] = &n.Priority
		}
		updates := map[string]string{"title": op.Title, "success_criteria": op.SuccessCriteria, "action": op.Action, "priority": op.Priority}
		count := 0
		for name, value := range updates {
			if value == "" {
				continue
			}
			target, ok := fields[name]
			old, has := op.Expected[name]
			if !ok || !has || *target != old {
				return n, errors.New("description has a stale or invalid expected value")
			}
			if name == "success_criteria" && n.State == "done" {
				return n, errors.New("reopen Goal before changing completion criteria")
			}
			*target = value
			count++
		}
		if count == 0 || len(op.Expected) != count {
			return n, errors.New("description requires new values in top-level fields and current values for the same fields in expected; for step.describe supply action and expected.action")
		}
		return n, nil
	default:
		return n, fmt.Errorf("unsupported FGS operation %q", op.Op)
	}
}

func validateOperation(op Operation) error {
	if op.Op == "transport.invalid" {
		return errors.New("malformed FGS envelope; publish a corrected update or withdraw this identity")
	}
	if op.Priority != "" && op.Priority != "low" && op.Priority != "normal" && op.Priority != "high" {
		return errors.New("priority must be low, normal, or high")
	}
	if len(op.DataRefs) > 100 {
		return errors.New("Fact has too many data references")
	}
	for _, ref := range op.DataRefs {
		if strings.TrimSpace(ref) == "" || len(ref) > 2048 {
			return errors.New("invalid Fact data reference")
		}
	}

	if !keyPattern.MatchString(op.Key) {
		return errors.New("invalid Blackboard key")
	}
	fields := map[string]string{
		"goal.create":     "title success_criteria parent_goal",
		"goal.transition": "from to facts summary reason",
		"goal.describe":   "title success_criteria expected",
		"step.create":     "goal action inputs after priority executor handoff",
		"step.transition": "from to outputs reason executor handoff",
		"step.describe":   "action priority expected",
		"fact.append":     "step summary body corrects data_refs source outcome observation_scope",
	}
	allowed, ok := fields[op.Op]
	if !ok {
		return fmt.Errorf("unsupported FGS operation %q", op.Op)
	}
	raw, _ := json.Marshal(op)
	var values map[string]json.RawMessage
	_ = json.Unmarshal(raw, &values)
	for k, v := range values {
		if k != "op" && k != "key" && !strings.Contains(" "+allowed+" ", " "+k+" ") {
			return fmt.Errorf("field %s is not allowed for %s", k, op.Op)
		}
		var text string
		if json.Unmarshal(v, &text) == nil && strings.TrimSpace(text) == "" {
			return fmt.Errorf("field %s must not be blank", k)
		}
	}
	if len(op.Body) > 64*1024 {
		return errors.New("Fact body exceeds 64 KiB")
	}
	for _, keys := range [][]string{op.Inputs, op.Outputs, op.Facts, op.After} {
		seen := map[string]bool{}
		for _, k := range keys {
			if !keyPattern.MatchString(k) || seen[k] {
				return errors.New("invalid or duplicate node reference")
			}
			seen[k] = true
		}
	}
	return nil
}

func underGoal(nodes map[string]Node, key, ancestor string) bool {
	for key != "" {
		if key == ancestor {
			return true
		}
		key = nodes[key].ParentGoal
	}
	return false
}

func validateGraph(nodes map[string]Node) error {
	for _, n := range nodes {
		if n.Type != "goal" || n.State != "done" {
			continue
		}
		for _, child := range nodes {
			if child.Type == "goal" && child.Key != n.Key && underGoal(nodes, child.Key, n.Key) && child.State != "done" && child.State != "abandoned" {
				return errors.New("done Goal has an unfinished child Goal")
			}
			if child.Type == "step" && underGoal(nodes, child.Goal, n.Key) && child.State != "done" && child.State != "cancelled" {
				return errors.New("done Goal has unfinished Steps")
			}
		}
	}
	return nil
}

func stepTransition(from, to string) bool {
	switch from {
	case "open":
		return to == "running" || to == "blocked" || to == "done" || to == "cancelled"
	case "running":
		return to == "blocked" || to == "done" || to == "cancelled"
	case "blocked":
		return to == "open" || to == "done" || to == "cancelled"
	}
	return false
}
