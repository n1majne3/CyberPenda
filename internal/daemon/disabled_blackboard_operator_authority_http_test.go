package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/modelprovider"
	"pentest/internal/project"
	"pentest/internal/projectinterface"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

const disabledOutputOperatorToken = "disabled-output-operator-token"

func TestDisabledRuntimeBlackboardRequestUsesOrdinaryNoGrantAuthorization(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, disabledOutputOperatorToken)
	created := createDisabledOutputTask(t, fixture, task.BlackboardModeDisabled, "", nil)
	assertDisabledNoGrantBoundaries(t, fixture, created.ID, "configured")
}

func TestDefaultLoopbackRejectsTokenlessDisabledRuntimeBlackboardAuthority(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, "")
	created := createDisabledOutputTask(t, fixture, task.BlackboardModeDisabled, "", nil)
	assertDisabledNoGrantBoundaries(t, fixture, created.ID, "default-loopback")

	response := disabledOutputRequest(
		fixture, http.MethodGet, "/api/v2/sessions/host-runtime/blackboard/snapshot",
		"", "forged-host-runtime", "", "",
	)
	assertOrdinaryNoGrantResponse(t, response, "tokenless default-loopback Session Blackboard read")
}

func TestConfiguredOperatorTokenIsNotExposedAsGeneratedAccessURL(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, disabledOutputOperatorToken)
	if accessURL := fixture.server.GeneratedOperatorAccessURL(); accessURL != "" {
		t.Fatalf("configured operator credential was exposed through generated access seam: %q", accessURL)
	}
}

func assertDisabledNoGrantBoundaries(t *testing.T, fixture disabledOutputAuthorityFixture, taskID, label string) {
	t.Helper()
	response := disabledOutputRequest(
		fixture, http.MethodPost,
		"/api/v2/projects/"+fixture.projectID+"/tasks/"+taskID+"/blackboard/evidence:retain",
		"", "forged-host-runtime", label+"-tokenless-retain", `{}`,
	)
	assertOrdinaryNoGrantResponse(t, response, label+" Evidence retain")
}

func assertOrdinaryNoGrantResponse(t *testing.T, response *httptest.ResponseRecorder, action string) {
	t.Helper()
	if response.Code != http.StatusUnauthorized ||
		!strings.Contains(response.Body.String(), `"code":"authority_denied"`) ||
		strings.Contains(response.Body.String(), "blackboard_disabled") {
		t.Fatalf("%s crossed operator authority: status=%d body=%s", action, response.Code, response.Body.String())
	}
}

type failBeforeEvidenceReservation struct{}

func (failBeforeEvidenceReservation) FailAfter(point blackboardv2.EvidenceFailurePoint) error {
	if point == blackboardv2.EvidenceFailureBeforeReservation {
		return errors.New("injected failure before Evidence reservation")
	}
	return nil
}

type disabledOutputAuthorityFixture struct {
	server        *Server
	projectID     string
	profileID     string
	runtimeRoot   string
	artifactRoot  string
	operatorToken string
}

type authorityProviderSessionFactory struct {
	*recordingProviderSessionFactory
}

func newDisabledOutputAuthorityFixture(t *testing.T, authToken string) disabledOutputAuthorityFixture {
	t.Helper()
	root := t.TempDir()
	artifactRoot := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactRoot, 0o700); err != nil {
		t.Fatalf("create Artifact Root: %v", err)
	}
	providerSession := fakeprovider.New(fakeprovider.Config{
		SessionID: "disabled-output-session",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true,
			SendTurn:          true,
		},
	})
	recordingFactory := &recordingProviderSessionFactory{session: providerSession, adapter: &persistentTestAdapter{}}
	factory := &authorityProviderSessionFactory{recordingProviderSessionFactory: recordingFactory}
	runtimeRoot := filepath.Join(root, "runs")
	server, err := NewServer(Config{
		Version: "test", DBPath: filepath.Join(root, "pentest.db"), RuntimeRoot: runtimeRoot,
		ArtifactRoot: artifactRoot, AuthToken: authToken,
		DisableBuiltinSkills:   true,
		ProviderSessionFactory: factory,
	})
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	createdProject, err := server.projects.Create(
		"Disabled output authority", "", project.Scope{Domains: []string{"example.test"}}, project.Defaults{},
	)
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	if _, err := server.db.Exec(`UPDATE projects SET blackboard_protocol='legacy' WHERE id=?`, createdProject.ID); err != nil {
		t.Fatal(err)
	}
	provider, err := server.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Disabled Output Provider", BaseURL: "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog:   modelprovider.Catalog{Manual: []string{"gpt-test"}, DefaultModel: "gpt-test"},
	})
	if err != nil {
		t.Fatalf("create Model Provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-disabled-output")
	profile, err := server.profiles.Create("Disabled Output Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		ModelProviderID: provider.ID, ModelOverride: "gpt-test", BinaryPath: "/bin/sh", DefaultRunner: "host",
	})
	if err != nil {
		t.Fatalf("create Runtime Profile: %v", err)
	}
	operatorToken := strings.TrimSpace(authToken)
	if operatorToken == "" {
		accessURL := server.GeneratedOperatorAccessURL()
		parsed, parseErr := url.Parse(accessURL)
		if parseErr != nil {
			t.Fatalf("parse generated operator access URL: %v", parseErr)
		}
		operatorToken = parsed.Query().Get("token")
		if operatorToken == "" {
			t.Fatalf("generated operator access URL omitted its bearer capability: %q", accessURL)
		}
	}
	return disabledOutputAuthorityFixture{
		server: server, projectID: createdProject.ID, profileID: profile.ID, runtimeRoot: runtimeRoot, artifactRoot: artifactRoot,
		operatorToken: operatorToken,
	}
}

func createDisabledOutputTask(
	t *testing.T,
	fixture disabledOutputAuthorityFixture,
	mode task.BlackboardMode,
	attachmentName string,
	attachmentContents []byte,
) task.Task {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"type": "pentest", "goal": "produce selected operator evidence",
		"runtime_profile_id": fixture.profileID, "runner": "host",
		"run_controls": map[string]any{
			"host_activated": true, "blackboard_mode": mode,
		},
	})
	if err != nil {
		t.Fatalf("encode Task launch payload: %v", err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("payload", string(payload)); err != nil {
		t.Fatalf("write Task launch payload: %v", err)
	}
	if attachmentName != "" {
		part, createErr := writer.CreateFormFile("attachments", attachmentName)
		if createErr != nil {
			t.Fatalf("create Task attachment: %v", createErr)
		}
		if _, writeErr := part.Write(attachmentContents); writeErr != nil {
			t.Fatalf("write Task attachment: %v", writeErr)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close Task launch body: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+fixture.projectID+"/tasks", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+fixture.operatorToken)
	response := httptest.NewRecorder()
	fixture.server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create %s Task status = %d body %s", mode, response.Code, response.Body.String())
	}
	var created task.Task
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatalf("decode %s Task: %v", mode, err)
	}
	return created
}

func mustOperatorV2Request(
	t *testing.T,
	fixture disabledOutputAuthorityFixture,
	actor, method, path, idempotencyKey, body string,
	wantStatus int,
) []byte {
	t.Helper()
	response := disabledOutputRequest(fixture, method, path, fixture.operatorToken, actor, idempotencyKey, body)
	if response.Code != wantStatus {
		t.Fatalf("%s %s status = %d, want %d; body=%s", method, path, response.Code, wantStatus, response.Body.String())
	}
	return append([]byte(nil), response.Body.Bytes()...)
}

func disabledOutputRequest(
	fixture disabledOutputAuthorityFixture,
	method, path, token, actor, idempotencyKey, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if actor != "" {
		request.Header.Set(projectinterface.OperatorActorHeader, actor)
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	response := httptest.NewRecorder()
	fixture.server.ServeHTTP(response, request)
	return response
}

func getDisabledOutputBody(
	t *testing.T,
	fixture disabledOutputAuthorityFixture,
	path, token string,
	wantStatus int,
) []byte {
	t.Helper()
	response := disabledOutputRequest(fixture, http.MethodGet, path, token, "", "", "")
	if response.Code != wantStatus {
		t.Fatalf("GET %s status = %d, want %d; body=%s", path, response.Code, wantStatus, response.Body.String())
	}
	return append([]byte(nil), response.Body.Bytes()...)
}

func getDisabledOutputJSON(
	t *testing.T,
	fixture disabledOutputAuthorityFixture,
	path, token string,
	target any,
) {
	t.Helper()
	body := getDisabledOutputBody(t, fixture, path, token, http.StatusOK)
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("decode GET %s: %v body=%s", path, err, body)
	}
}

func readDisabledOutputTask(t *testing.T, fixture disabledOutputAuthorityFixture, taskID string) task.Task {
	t.Helper()
	var detail task.Task
	getDisabledOutputJSON(
		t, fixture, "/api/projects/"+fixture.projectID+"/tasks/"+taskID,
		fixture.operatorToken, &detail,
	)
	return detail
}

type disabledOutputDashboard struct {
	Counts struct {
		Tasks    int `json:"tasks"`
		Facts    int `json:"facts"`
		Findings int `json:"findings"`
		Evidence int `json:"evidence"`
	} `json:"counts"`
}

func readDisabledOutputDashboard(t *testing.T, fixture disabledOutputAuthorityFixture) disabledOutputDashboard {
	t.Helper()
	var dashboard disabledOutputDashboard
	getDisabledOutputJSON(
		t, fixture, "/api/projects/"+fixture.projectID+"/dashboard",
		fixture.operatorToken, &dashboard,
	)
	return dashboard
}

func assertBlackboardV2Error(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("Blackboard error status = %d, want %d; body=%s", response.Code, status, response.Body.String())
	}
	var envelope struct {
		Error *blackboardv2.Error `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil || envelope.Error == nil {
		t.Fatalf("decode Blackboard error: error=%#v decode=%v", envelope.Error, err)
	}
	if envelope.Error.Code != code {
		t.Fatalf("Blackboard error code = %q, want %q; error=%#v", envelope.Error.Code, code, envelope.Error)
	}
}
