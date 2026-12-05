package runner

import (
	"bytes"
	"encoding/json"
	"regexp"
	"testing"

	detailedjsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFGSInstructionsExampleMatchesSchema(t *testing.T) {
	block := regexp.MustCompile("(?s)```json\\n(.*?)\\n```").FindStringSubmatch(fgsInstructions)
	if len(block) != 2 {
		t.Fatal("FGS instructions must contain exactly one json example block")
	}
	document, err := detailedjsonschema.UnmarshalJSON(bytes.NewReader([]byte(block[1])))
	if err != nil {
		t.Fatalf("example is not valid JSON: %v", err)
	}
	schemaDocument, err := detailedjsonschema.UnmarshalJSON(bytes.NewReader(fgsInputSchema))
	if err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	compiler := detailedjsonschema.NewCompiler()
	if err := compiler.AddResource("fgs-input.schema.json", schemaDocument); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("fgs-input.schema.json")
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	if err := schema.Validate(document); err != nil {
		t.Fatalf("instruction example does not validate against the projected schema: %v", err)
	}
	var shape struct {
		Operations []map[string]any `json:"operations"`
	}
	if err := json.Unmarshal([]byte(block[1]), &shape); err != nil {
		t.Fatal(err)
	}
	if len(shape.Operations) == 0 {
		t.Fatal("example batch must contain operations")
	}
}

func TestFGSInstructionsBudget(t *testing.T) {
	// The protocol prose is deliberately compressed: schema shape, state
	// enums, and recovery steps are enforced by the CLI validator and its
	// error messages. Keep the prompt budget tight so removed detail does
	// not grow back.
	const budget = 5200
	if len(fgsInstructions) > budget {
		t.Fatalf("FGS instructions are %d bytes, budget allows %d", len(fgsInstructions), budget)
	}
	if len(FGSLaunchInstruction) > 1300 {
		t.Fatalf("FGS launch instruction is %d bytes, budget allows 1300", len(FGSLaunchInstruction))
	}
}
