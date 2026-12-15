package daemon_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pentest/internal/credential"
)

func TestProjectCredentialEndpointsCheckScope(t *testing.T) {
	server := newDaemon(t)
	projectPath := func(id string) string { return "/api/projects/" + id + "/credential-bindings" }
	first := projectPath(createProject(t, server, `{"name":"first"}`))
	second := projectPath(createProject(t, server, `{"name":"second"}`))
	global := "/api/credential-bindings"
	const input = `{"credential_ref":"example","source":{"kind":"literal","value":"fake-value","destination_env":"EXAMPLE"}}`
	create := func(path string) credential.Binding {
		t.Helper()
		response := putBindingRaw(t, server, path, input)
		var binding credential.Binding
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &binding) != nil || binding.ID == "" {
			t.Fatalf("could not create binding: HTTP %d", response.Code)
		}
		return binding
	}
	projectBinding := create(first)
	globalBinding := create(global)
	for _, test := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, projectPath("missing"), http.StatusNotFound},
		{http.MethodDelete, second + "/" + projectBinding.ID, http.StatusNotFound},
		{http.MethodDelete, first + "/" + globalBinding.ID, http.StatusNotFound},
		{http.MethodDelete, global + "/" + projectBinding.ID, http.StatusNotFound},
		{http.MethodDelete, first + "/" + projectBinding.ID, http.StatusNoContent},
		{http.MethodDelete, first + "/" + projectBinding.ID, http.StatusNotFound},
		{http.MethodDelete, global + "/" + globalBinding.ID, http.StatusNoContent},
	} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code != test.want {
			t.Errorf("%s %s returned %d, want %d", test.method, test.path, response.Code, test.want)
		}
	}
}
