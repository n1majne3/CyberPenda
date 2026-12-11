package blackboardv2contract_test

import (
	"strings"
	"testing"
)

func TestHarnessRejectsAmbiguousJSON(t *testing.T) {
	harness := mustHarness(t)
	valid := `{"idempotency_key":"strict-json","key":"evidence:output","source_path":"output.txt","artifact_type":"text","summary":"Selected output"}`
	for _, test := range []struct {
		name string
		raw  string
		want bool
	}{
		{name: "one document", raw: valid, want: true},
		{name: "trailing space", raw: valid + " \n\t", want: true},
		{name: "second object", raw: valid + `{}`},
		{name: "second scalar", raw: valid + ` true`},
		{name: "trailing invalid JSON", raw: valid + ` !`},
		{name: "empty input"},
		{name: "incomplete object", raw: `{"schema":`},
		{name: "duplicate root field", raw: `{"idempotency_key":"strict-json",` + valid[1:]},
		{name: "duplicate nested field", raw: strings.Replace(valid, `"artifact_type":"text"`, `"artifact_type":"text","artifact_type":"file"`, 1)},
		{name: "escaped duplicate field", raw: strings.Replace(valid, `"artifact_type":"text"`, `"artifact_type":"text","artifact_ty\u0070e":"file"`, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := harness.Validate("retainEvidenceRequest", []byte(test.raw))
			if (err == nil) != test.want {
				t.Fatalf("Validate() = %v; want valid %t", err, test.want)
			}
		})
	}
}
