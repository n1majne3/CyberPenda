package blackboardv2contract_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAPIAndTrustedToolsFreezeTheAcceptedV2Adapters(t *testing.T) {
	harness := mustHarness(t)

	openAPIRaw, err := harness.OpenAPI()
	if err != nil {
		t.Fatalf("load v2 OpenAPI: %v", err)
	}
	var openAPI struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			Parameters []struct {
				Name     string `json:"name"`
				In       string `json:"in"`
				Required bool   `json:"required"`
				Schema   struct {
					Default any      `json:"default"`
					Maximum *float64 `json:"maximum"`
				} `json:"schema"`
			} `json:"parameters"`
			Responses map[string]json.RawMessage `json:"responses"`
			Security  []map[string][]string      `json:"security"`
		} `json:"paths"`
		Components struct {
			SecuritySchemes map[string]any `json:"securitySchemes"`
		} `json:"components"`
	}
	if err := json.Unmarshal(openAPIRaw, &openAPI); err != nil {
		t.Fatalf("decode v2 OpenAPI: %v", err)
	}
	if openAPI.OpenAPI != "3.1.0" {
		t.Fatalf("OpenAPI version = %q, want 3.1.0", openAPI.OpenAPI)
	}
	if len(openAPI.Components.SecuritySchemes) != 2 || openAPI.Components.SecuritySchemes["continuationGrant"] == nil || openAPI.Components.SecuritySchemes["daemonAuth"] == nil {
		t.Fatalf("OpenAPI security schemes = %v, want continuation grant and daemon auth", openAPI.Components.SecuritySchemes)
	}

	wantOperations := map[string]string{
		"/api/v2/projects/{project_id}/blackboard/snapshot":                        "get",
		"/api/v2/projects/{project_id}/blackboard/health":                          "get",
		"/api/v2/projects/{project_id}/blackboard/records/{key}":                   "get",
		"/api/v2/projects/{project_id}/blackboard/records/{key}/history":           "get",
		"/api/v2/projects/{project_id}/tasks/{task_id}/blackboard/evidence:retain": "post",
		"/api/v2/projects/{project_id}/reports/pentest":                            "get",
		"/api/v2/projects/{project_id}/reports/ctf-solution":                       "get",
		"/api/v2/sessions/{session_id}/blackboard/snapshot":                        "get",
		"/api/v2/sessions/{session_id}/blackboard/health":                          "get",
		"/api/v2/sessions/{session_id}/blackboard/records/{key}":                   "get",
		"/api/v2/sessions/{session_id}/blackboard/records/{key}/history":           "get",
	}
	if len(openAPI.Paths) != len(wantOperations) {
		t.Fatalf("OpenAPI paths = %d, want exactly %d v2 paths", len(openAPI.Paths), len(wantOperations))
	}
	for path, method := range wantOperations {
		operation, ok := openAPI.Paths[path][method]
		if !ok {
			t.Errorf("OpenAPI missing %s %s", method, path)
			continue
		}
		for _, status := range []string{"400", "401", "403", "404", "500", "503"} {
			if operation.Responses[status] == nil {
				t.Errorf("OpenAPI %s %s missing honest status %s", method, path, status)
			}
		}
		if method == "get" {
			if len(operation.Security) != 2 || len(operation.Security[0]["continuationGrant"]) != 0 || len(operation.Security[1]["daemonAuth"]) != 0 {
				t.Errorf("OpenAPI %s %s security = %v, want continuationGrant or daemonAuth", method, path, operation.Security)
			}
		}
		if method == "post" {
			if len(operation.Security) != 1 || len(operation.Security[0]["daemonAuth"]) != 0 {
				t.Errorf("OpenAPI %s %s security = %v, want daemonAuth only", method, path, operation.Security)
			}
			if !hasRequiredParameter(operation.Parameters, "Idempotency-Key", "header") {
				t.Errorf("OpenAPI %s %s does not require Idempotency-Key", method, path)
			}
			for _, status := range []string{"409", "422"} {
				if operation.Responses[status] == nil {
					t.Errorf("OpenAPI %s %s missing semantic status %s", method, path, status)
				}
			}
		}
	}
	for _, path := range []string{
		"/api/v2/projects/{project_id}/blackboard/records/{key}/history",
		"/api/v2/sessions/{session_id}/blackboard/records/{key}/history",
	} {
		history := openAPI.Paths[path]["get"]
		if !hasHistoryPagination(history.Parameters) {
			t.Errorf("OpenAPI %s does not freeze opaque cursor pagination with default 20 and maximum 100", path)
		}
		if hasNamedParameter(history.Parameters, "If-None-Match", "header") || history.Responses["304"] != nil {
			t.Errorf("OpenAPI %s must keep paginated history non-conditional", path)
		}
	}

	tools, err := harness.TrustedTools()
	if err != nil {
		t.Fatalf("load trusted-tool schemas: %v", err)
	}
	if len(tools) != 0 {
		t.Fatalf("trusted Runtime tools = %d, want none after legacy v2 writes retired", len(tools))
	}
}

func TestToolInputSchemaIncludesOnlyTransitiveRootDefs(t *testing.T) {
	harness := mustHarness(t)
	schema, err := harness.ToolInputSchema("retainEvidenceRequest")
	if err != nil {
		t.Fatalf("ToolInputSchema(retainEvidenceRequest): %v", err)
	}
	if schema.Type != "object" {
		t.Fatalf("retainEvidenceRequest schema type = %q, want object", schema.Type)
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal retainEvidenceRequest schema: %v", err)
	}
	var encoded map[string]any
	if err := json.Unmarshal(raw, &encoded); err != nil {
		t.Fatalf("decode retainEvidenceRequest schema: %v", err)
	}
	defs, _ := encoded["$defs"].(map[string]any)
	if defs == nil {
		defs = map[string]any{}
	}
	unrelated := []string{
		"migrationPlan", "migrationProjectPlan", "migrationDecision", "migrationBlocker",
		"migrationMapping", "migrationResult", "migrationSource", "migrationValidation",
		"migrationProjectResult", "runtimeSnapshot", "snapshotKnowledge", "snapshotWork",
		"errorEnvelope", "errorBody", "unauthenticatedErrorEnvelope",
		"currentDetail", "semanticHistory",
	}
	for _, name := range unrelated {
		if _, ok := defs[name]; ok {
			t.Errorf("retainEvidenceRequest $defs includes unrelated %q", name)
		}
	}
	const prefix = `#/$defs/`
	blob := string(raw)
	for {
		index := strings.Index(blob, prefix)
		if index < 0 {
			break
		}
		blob = blob[index+len(prefix):]
		end := 0
		for end < len(blob) {
			c := blob[end]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
				end++
				continue
			}
			break
		}
		name := blob[:end]
		blob = blob[end:]
		if name == "" {
			continue
		}
		if _, ok := defs[name]; !ok {
			t.Errorf("retainEvidenceRequest unresolved $ref %q", name)
		}
	}
	if !bytes.Contains(raw, []byte(`"additionalProperties":false`)) && !bytes.Contains(raw, []byte(`"additionalProperties": false`)) {
		t.Errorf("retainEvidenceRequest schema is not closed: %s", raw)
	}
}

func hasNamedParameter(parameters []struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   struct {
		Default any      `json:"default"`
		Maximum *float64 `json:"maximum"`
	} `json:"schema"`
}, name, in string) bool {
	for _, parameter := range parameters {
		if parameter.Name == name && parameter.In == in {
			return true
		}
	}
	return false
}

func hasRequiredParameter(parameters []struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   struct {
		Default any      `json:"default"`
		Maximum *float64 `json:"maximum"`
	} `json:"schema"`
}, name, in string) bool {
	for _, parameter := range parameters {
		if parameter.Name == name && parameter.In == in && parameter.Required {
			return true
		}
	}
	return false
}

func hasHistoryPagination(parameters []struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   struct {
		Default any      `json:"default"`
		Maximum *float64 `json:"maximum"`
	} `json:"schema"`
}) bool {
	cursor := false
	limit := false
	for _, parameter := range parameters {
		switch parameter.Name {
		case "cursor":
			cursor = parameter.In == "query" && !parameter.Required
		case "limit":
			defaultLimit, ok := parameter.Schema.Default.(float64)
			limit = parameter.In == "query" && !parameter.Required && ok && defaultLimit == 20 && parameter.Schema.Maximum != nil && *parameter.Schema.Maximum == 100
		}
	}
	return cursor && limit
}
