package traffic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMaskingCoversEscapedJSONSecretsErrorsAndBrokenQueries(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://user:pass@example.com/login?token=secret%zz"
	input.RequestBody = `{"password":"abc\\\"def-secret"}`
	input.Error = `Post "https://user:pass@example.com/login?token=secret%zz": dial failed`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	exchange := result.Exchange
	for _, leaked := range []string{"abc", "def-secret", "user:pass", "token=secret%zz"} {
		if strings.Contains(exchange.RequestBody, leaked) || strings.Contains(exchange.Error, leaked) || strings.Contains(exchange.URL, leaked) {
			t.Fatalf("secret %q leaked: body=%q error=%q url=%q", leaked, exchange.RequestBody, exchange.Error, exchange.URL)
		}
	}
}

func TestProviderExclusionsArePathAwareAndRemembered(t *testing.T) {
	service, projects, db := newTestService(t)
	projectID := createProject(t, projects)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO model_providers (id,name,base_url,protocols_json,endpoints_json,catalog_json,created_at,updated_at) VALUES ('provider-1','Proxy','https://proxy.example/v1','[]','[]','{}',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	input := validInput()
	input.URL = "https://proxy.example/v1/chat/completions"
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil || result.Disposition != DispositionExcluded {
		t.Fatalf("provider path result=%#v err=%v", result, err)
	}
	input.URL = "https://proxy.example/public/status"
	result, err = service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil || result.Disposition != DispositionRecorded {
		t.Fatalf("shared host app result=%#v err=%v", result, err)
	}
	if _, err := db.Exec(`UPDATE model_providers SET base_url='https://replacement.example/v1' WHERE id='provider-1'`); err != nil {
		t.Fatal(err)
	}
	input.URL = "https://proxy.example/v1/chat/completions"
	result, err = service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil || result.Disposition != DispositionExcluded {
		t.Fatalf("remembered provider result=%#v err=%v", result, err)
	}
}

func TestOrdinaryWebSearchFieldIsNotExcluded(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://example.com/api/preferences"
	input.RequestBody = `{"web_search":true}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatal(err)
	}
	if result.Disposition != DispositionRecorded {
		t.Fatalf("ordinary JSON discarded: %#v", result)
	}
}

func TestMaskingCoversCamelCaseSecretNames(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"accessToken":"json-secret","clientSecret":"client-secret","PassWord":"mixed-secret"}`
	input.ResponseBody = `accessToken=form-secret&apiKey: key-secret`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"json-secret", "client-secret", "mixed-secret", "form-secret", "key-secret"} {
		if strings.Contains(result.Exchange.RequestBody, leaked) || strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret %q leaked: request=%q response=%q", leaked, result.Exchange.RequestBody, result.Exchange.ResponseBody)
		}
	}
}

func TestFormMaskingKeepsJSONValidAndMasksBearerValues(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `accessToken=Bearer abcdef123456789`
	input.ResponseBody = `{"note":"accessToken: expired"}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.RequestBody, "abcdef123456789") {
		t.Fatalf("bearer credential leaked: %q", result.Exchange.RequestBody)
	}
	if strings.Contains(result.Exchange.ResponseBody, "expired") {
		t.Fatalf("form secret leaked: %q", result.Exchange.ResponseBody)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(result.Exchange.ResponseBody), &decoded); err != nil || decoded["note"] == "" {
		t.Fatalf("masked JSON invalid: body=%q err=%v decoded=%#v", result.Exchange.ResponseBody, err, decoded)
	}
}

func TestMaskingCoversEscapedAndCompoundBodySecretNames(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"\u0070assword":"hunter2","nested":{"user_password":"nested-secret","secret_key":"key-secret","cookie":"session=abc","userAPIKey":"api-secret","user&password":"amp-secret","accesstoken":"access-secret","clientsecret":"client-secret","authtoken":"auth-secret","idtoken":"id-secret"},"note":"accessToken: expired \\\"quoted\\\""}`
	input.ResponseBody = `user_password=form-secret&secret_key: key-secret&cookie=sessionid%3Dabc&password=alpha token=beta&user%5Fpassword=encoded-secret&refreshtoken=refresh-secret&sessiontoken=session-secret&csrftoken=csrf-secret&xsrftoken=xsrf-secret`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"hunter2", "nested-secret", "key-secret", "session=abc", "api-secret", "amp-secret", "expired", "quoted", "form-secret", "sessionid%3Dabc", "alpha", "beta", "encoded-secret", "access-secret", "client-secret", "refresh-secret", "session-secret", "auth-secret", "id-secret", "csrf-secret", "xsrf-secret"} {
		if strings.Contains(result.Exchange.RequestBody, leaked) || strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret %q leaked: request=%q response=%q", leaked, result.Exchange.RequestBody, result.Exchange.ResponseBody)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.Exchange.RequestBody), &decoded); err != nil {
		t.Fatalf("masked request JSON invalid: body=%q err=%v", result.Exchange.RequestBody, err)
	}
}

func TestMaskingCoversJSONStreamsWithoutRewritingUnrelatedEvidence(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = "{\"password\":\"ndjson-secret\"}\n{\"note\":\"first\"}\n{\"password\":\"incomplete-secret\""
	input.RequestBody += "\n{\"payload\":\"{\\\"password\\\":\\\"wrapped-secret\\\"}<b>nested</b>\"}"
	input.ResponseBody = `{"password":"response-secret","html":"<b>keep</b>","duplicate":"first","duplicate":"second"}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"ndjson-secret", "incomplete-secret", "wrapped-secret", "response-secret"} {
		if strings.Contains(result.Exchange.RequestBody, leaked) || strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret %q leaked: request=%q response=%q", leaked, result.Exchange.RequestBody, result.Exchange.ResponseBody)
		}
	}
	for _, kept := range []string{"<b>keep</b>", `"duplicate":"first"`, `"duplicate":"second"`} {
		if !strings.Contains(result.Exchange.ResponseBody, kept) {
			t.Fatalf("unrelated evidence %q lost: %q", kept, result.Exchange.ResponseBody)
		}
	}
	if !strings.Contains(result.Exchange.RequestBody, "<b>nested</b>") {
		t.Fatalf("nested HTML evidence lost: %q", result.Exchange.RequestBody)
	}
}

func TestTransportErrorMaskingKeepsHostnamesAndErrorBudget(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://user:pass@example.com/login?token=secret-token"
	input.Error = strings.Repeat("lookup pass.example; ", 40) + "token secret-token"
	if len(input.Error) > MaxErrorBytes {
		t.Fatalf("test error is too large: %d", len(input.Error))
	}
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.Error, "secret-token") {
		t.Fatalf("query secret leaked: %q", result.Exchange.Error)
	}
	if strings.Count(result.Exchange.Error, "pass.example") != 40 {
		t.Fatalf("hostname evidence changed: %q", result.Exchange.Error)
	}
}

func TestMaskingKeepsEscapedJSONAssignmentsValid(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"note":"password=\"plaintext-secret\"","status":"ok"}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.RequestBody, "plaintext-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.RequestBody)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.Exchange.RequestBody), &decoded); err != nil {
		t.Fatalf("masked request JSON invalid: body=%q err=%v", result.Exchange.RequestBody, err)
	}
}

func TestMaskingKeepsUnmatchedEscapedQuoteInsideJSONString(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"note":"password=\"unterminated-secret","status":"ok"}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.RequestBody, "unterminated-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.RequestBody)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.Exchange.RequestBody), &decoded); err != nil {
		t.Fatalf("masked request JSON invalid: body=%q err=%v", result.Exchange.RequestBody, err)
	}
	if decoded["status"] != "ok" {
		t.Fatalf("unrelated JSON field was lost: body=%q decoded=%v", result.Exchange.RequestBody, decoded)
	}
}

func TestMaskingCoversQuotedNamesBeforeEquals(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = "\"password\"=\"quoted-secret\"\n\"user%5Fpassword\"=\"encoded-secret\""
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"quoted-secret", "encoded-secret"} {
		if strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret leaked: %q", result.Exchange.ResponseBody)
		}
	}
}

func TestMaskingCoversDelimitersInsideBareJSONSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"password":alpha&omega`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"alpha", "omega"} {
		if strings.Contains(result.Exchange.RequestBody, leaked) {
			t.Fatalf("secret fragment %q leaked: %q", leaked, result.Exchange.RequestBody)
		}
	}
}

func TestMaskingDoesNotTreatQuotedDiagnosticAsKey(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = `"password=alpha-secret"=irrelevant`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.ResponseBody, "alpha-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.ResponseBody)
	}
	if !strings.Contains(result.Exchange.ResponseBody, "=irrelevant") {
		t.Fatalf("unrelated value was erased: %q", result.Exchange.ResponseBody)
	}
}

func TestMaskingKeepsAdjacentFieldsAfterUnquotedJSONValue(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"password":alpha-secret&"next"=1&next2=2`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.RequestBody, "alpha-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.RequestBody)
	}
	for _, kept := range []string{"\"next\"=1", "next2=2"} {
		if !strings.Contains(result.Exchange.RequestBody, kept) {
			t.Fatalf("adjacent field %q was erased: %q", kept, result.Exchange.RequestBody)
		}
	}
}

func TestMaskingKeepsJavaScriptAndMasksUnpairedQuoteSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestBody = `{"password":alpha&"beta=1`
	input.ResponseBody = `switch(x){case "Session & Settings":openSettings();break;}`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"alpha", "beta"} {
		if strings.Contains(result.Exchange.RequestBody, leaked) {
			t.Fatalf("secret fragment %q leaked: %q", leaked, result.Exchange.RequestBody)
		}
	}
	if !strings.Contains(result.Exchange.ResponseBody, "openSettings()") {
		t.Fatalf("JavaScript evidence was erased: %q", result.Exchange.ResponseBody)
	}
}

func TestMaskingCoversQuotedPlaintextSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = `note=1 password="plaintext-secret"`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.ResponseBody, "plaintext-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.ResponseBody)
	}
}

func TestMaskingCoversRawQuotesInsideEscapedQuotedSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = `password=\"alpha"beta\"`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"alpha", "beta"} {
		if strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret fragment %q leaked: %q", leaked, result.Exchange.ResponseBody)
		}
	}
}

func TestMaskingCoversEscapedQuotedPlaintextSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = `password=\"plaintext-secret\"`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if strings.Contains(result.Exchange.ResponseBody, "plaintext-secret") {
		t.Fatalf("secret leaked: %q", result.Exchange.ResponseBody)
	}
	if !strings.Contains(result.Exchange.ResponseBody, `\"[redacted]\"`) {
		t.Fatalf("escaped quotes were not preserved: %q", result.Exchange.ResponseBody)
	}
}

func TestMaskingCoversApostrophesInPlaintextSecrets(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.ResponseBody = `password=alpha'beta"gamma"delta`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"alpha'beta", "beta", "gamma", "delta"} {
		if strings.Contains(result.Exchange.ResponseBody, leaked) {
			t.Fatalf("secret fragment %q leaked: %q", leaked, result.Exchange.ResponseBody)
		}
	}
}

func TestTransportErrorMaskingDoesNotRejectExpandedRedaction(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.Error = strings.Repeat("token=a;", 100)
	if len(input.Error) > MaxErrorBytes {
		t.Fatalf("test error is too large: %d", len(input.Error))
	}
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(result.Exchange.Error) > MaxErrorBytes {
		t.Fatalf("masked error exceeds budget: %d", len(result.Exchange.Error))
	}
	if strings.Contains(result.Exchange.Error, "token=a") {
		t.Fatalf("short token values leaked: %q", result.Exchange.Error)
	}
}

func TestTransportErrorMasksRedirectPathsAndSentencePunctuation(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://user:pass@example.com/login?token=secret-token"
	input.Error = `redirected to https://example.com/reset/pass?next=home. token secret-token.`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for _, leaked := range []string{"secret-token", "/pass", "reset/pass"} {
		if strings.Contains(result.Exchange.Error, leaked) {
			t.Fatalf("secret %q leaked: %q", leaked, result.Exchange.Error)
		}
	}
	if !strings.Contains(result.Exchange.Error, "https://example.com/reset/") {
		t.Fatalf("redirect evidence was lost: %q", result.Exchange.Error)
	}
}

func TestTransportErrorMasksURLSecretsBeforeEvidenceSnapshot(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://user:pass@example.com/login?token=secret-token&service_apikey=query-key&next=%2F"
	input.Error = `Post "https://user:pass@example.com/login?token=secret-token&next=%2F": token secret-token for user:pass`
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	snapshot, _, _, err := RenderEvidenceSnapshot(*result.Exchange)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	for _, leaked := range []string{"secret-token", "user:pass", "query-key"} {
		if strings.Contains(result.Exchange.Error, leaked) || strings.Contains(result.Exchange.URL, leaked) || strings.Contains(snapshot, leaked) {
			t.Fatalf("secret %q leaked: error=%q url=%q snapshot=%q", leaked, result.Exchange.Error, result.Exchange.URL, snapshot)
		}
	}
	if !strings.Contains(result.Exchange.Error, "for") {
		t.Fatalf("error diagnostic was lost: %q", result.Exchange.Error)
	}
}
