package daemon_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLaunchTaskNoProgressRecoveryControlValidationAndRoundTrip(t *testing.T) {
	server := newDaemon(t)
	projectID := createProject(t, server, `{"name":"Acme","scope":{"domains":["example.com"]}}`)
	profileID := createRuntimeProfile(t, server, `{"name":"Fake","provider":"fake"}`)

	validBody := []byte(`{
		"type":"pentest","goal":"enumerate example.com",
		"runtime_profile_id":` + quoteJSON(profileID) + `,
		"runner":"sandbox",
		"run_controls":{"no_progress_recovery_seconds":180}
	}`)
	validResp := httptest.NewRecorder()
	server.ServeHTTP(validResp, httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/tasks", bytes.NewReader(validBody)))
	if validResp.Code != http.StatusCreated {
		t.Fatalf("valid no-progress control status = %d, want 201; body=%s", validResp.Code, validResp.Body.String())
	}
	var created struct {
		RunControls struct {
			NoProgressRecoverySeconds int `json:"no_progress_recovery_seconds"`
		} `json:"run_controls"`
	}
	if err := json.NewDecoder(validResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode valid response: %v", err)
	}
	if created.RunControls.NoProgressRecoverySeconds != 180 {
		t.Fatalf("no_progress_recovery_seconds = %d, want 180", created.RunControls.NoProgressRecoverySeconds)
	}

	invalidBody := []byte(`{
		"type":"pentest","goal":"enumerate example.com",
		"runtime_profile_id":` + quoteJSON(profileID) + `,
		"runner":"sandbox",
		"run_controls":{"no_progress_recovery_seconds":-1}
	}`)
	invalidResp := httptest.NewRecorder()
	server.ServeHTTP(invalidResp, httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/tasks", bytes.NewReader(invalidBody)))
	if invalidResp.Code != http.StatusBadRequest {
		t.Fatalf("negative no-progress control status = %d, want 400; body=%s", invalidResp.Code, invalidResp.Body.String())
	}
}
