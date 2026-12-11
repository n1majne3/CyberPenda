package blackboardv2input

import (
	"encoding/json"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
)

const validEvidenceInput = `{"idempotency_key":"input-test","key":"evidence:output","source_path":"output.txt","artifact_type":"text","summary":"Selected output"}`

func TestDecodeContractInputRejectsDuplicateFields(t *testing.T) {
	var valid blackboardv2.RetainEvidenceRequest
	if err := DecodeContractInput("retainEvidenceRequest", json.RawMessage(validEvidenceInput), &valid); err != nil {
		t.Fatalf("DecodeContractInput() rejected valid input: %v", err)
	}
	for _, test := range []struct{ name, raw string }{
		{"root", `{"idempotency_key":"input-test",` + validEvidenceInput[1:]},
		{"nested", strings.Replace(validEvidenceInput, `"artifact_type":"text"`, `"artifact_type":"invalid","artifact_type":"text"`, 1)},
		{"escaped field", strings.Replace(validEvidenceInput, `"artifact_type":"text"`, `"artifact_type":"text","artifact_ty\u0070e":"text"`, 1)},
		{"case-folded field", strings.Replace(validEvidenceInput, `"artifact_type":"text"`, `"artifact_type":"text","Artifact_type":"text"`, 1)},
		{"Unicode case-folded field", strings.Replace(validEvidenceInput, `"key":"evidence:output"`, `"key":"evidence:output","Key":"evidence:output"`, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			var target blackboardv2.RetainEvidenceRequest
			err := DecodeContractInput("retainEvidenceRequest", json.RawMessage(test.raw), &target)
			assertInvalidJSON(t, err)
			if target.IdempotencyKey != "" || target.Key != "" {
				t.Fatalf("DecodeContractInput() changed the target: %#v", target)
			}
		})
	}
}

func TestDecodeContractInputRejectsMalformedJSON(t *testing.T) {
	for _, raw := range []string{`{`, `{"key":`, validEvidenceInput + `{}`, validEvidenceInput + ` true`, validEvidenceInput + ` !`} {
		var target blackboardv2.RetainEvidenceRequest
		assertInvalidJSON(t, DecodeContractInput("retainEvidenceRequest", json.RawMessage(raw), &target))
	}
	var target blackboardv2.RetainEvidenceRequest
	err := DecodeContractInput("retainEvidenceRequest", nil, &target)
	if err == nil || err.Code != "invalid_schema" || err.Details["reason"] == "invalid_json" {
		t.Fatalf("DecodeContractInput() empty input = %#v; want invalid JSON", err)
	}
}

func assertInvalidJSON(t *testing.T, err *blackboardv2.Error) {
	t.Helper()
	if err == nil || err.Code != "invalid_schema" || err.Path != "arguments" || err.Retryable || err.Details["reason"] != "invalid_json" {
		t.Fatalf("DecodeContractInput() error = %#v; want invalid_schema at arguments with reason invalid_json", err)
	}
}

func TestRejectDuplicateJSONFieldsAtAnyDepth(t *testing.T) {
	for _, test := range []struct {
		raw  string
		want bool
	}{
		{raw: `{}`, want: true},
		{raw: `[]`, want: true},
		{raw: `null`, want: true},
		{raw: `1.0000000000000001`, want: true},
		{raw: `[{"key":1},{"key":2}]`, want: true},
		{raw: `{"items":[[{"key":1,"key":2}]]}`},
		{raw: `{"items":[[{"scope_status":1,"scope_ſtatus":2}]]}`},
		{raw: `{"items":[`},
		{raw: `{"items":{`},
	} {
		t.Run(test.raw, func(t *testing.T) {
			if err := rejectDuplicateJSONFields([]byte(test.raw)); (err == nil) != test.want {
				t.Fatalf("rejectDuplicateJSONFields() = %v; want valid %t", err, test.want)
			}
		})
	}
}

func TestDecodeContractInputRequiresValidUTF8(t *testing.T) {
	for _, name := range []string{"output.txt", "hôte-世界.txt", "�"} {
		var target blackboardv2.RetainEvidenceRequest
		raw := strings.Replace(validEvidenceInput, "output.txt", name, 1)
		if err := DecodeContractInput("retainEvidenceRequest", json.RawMessage(raw), &target); err != nil {
			t.Fatalf("DecodeContractInput() rejected valid UTF-8 %q: %v", name, err)
		}
	}
	for _, name := range []string{"\xff", "\xc0\xaf", "\xe2\x82", "\xed\xa0\x80"} {
		t.Run(name, func(t *testing.T) {
			target := blackboardv2.RetainEvidenceRequest{IdempotencyKey: "unchanged"}
			raw := strings.Replace(validEvidenceInput, "output.txt", name, 1)
			assertInvalidJSON(t, DecodeContractInput("retainEvidenceRequest", json.RawMessage(raw), &target))
			if target.IdempotencyKey != "unchanged" || target.Key != "" {
				t.Fatalf("DecodeContractInput() changed the target: %#v", target)
			}
		})
	}
}
