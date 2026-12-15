package daemon_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"pentest/internal/daemon"
)

func TestRetiredV1ProjectInterfaceRouteReturnsStableGoneOnFreshV2(t *testing.T) {
	server, err := daemon.NewServer(daemon.Config{
		Version: "v", DBPath: filepath.Join(t.TempDir(), "pi-v2.db"), DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/projects/any/blackboard/mutations"},
		{http.MethodGet, "/api/v2/projects/any/blackboard/snapshot"},
		{http.MethodPost, "/api/v2/projects/any/tasks/any/blackboard/evidence:retain"},
	} {
		request := httptest.NewRequest(tc.method, tc.path, nil)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404", tc.method, tc.path, response.Code)
		}
	}
}
