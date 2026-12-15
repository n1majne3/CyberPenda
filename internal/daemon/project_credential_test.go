package daemon_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pentest/internal/credential"
)

func TestProjectCredentialPutRejectsNativeAuthBindings(t *testing.T) {
	server := newDaemon(t)
	path := "/api/projects/" + createProject(t, server, `{"name":"first"}`) + "/credential-bindings"
	global := putBindingRaw(t, server, "/api/credential-bindings",
		`{"credential_ref":"global-auth","source":{"kind":"literal","value":"fake-global","destination_env":"ANTHROPIC_API_KEY"}}`)
	if global.Code != http.StatusOK {
		t.Fatalf("global PUT = %d, want 200", global.Code)
	}
	for _, input := range []string{
		`{"credential_ref":"global-auth","disabled":true}`,
		`{"credential_ref":"global-auth","source":{"kind":"literal","value":"fake-project","destination_env":"OTHER_ENV"}}`,
		`{"credential_ref":"project-auth","source":{"kind":"literal","value":"fake-project","destination_env":"ANTHROPIC_AUTH_TOKEN"}}`,
		`{"credential_ref":"OPENAI_API_KEY","source":{"kind":"literal","value":"fake-project","destination_env":"OTHER_ENV"}}`,
	} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodPut, path, strings.NewReader(input)))
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "runtime authentication") {
			t.Errorf("protected project PUT = %d, want 400 with runtime authentication error", response.Code)
		}
	}
}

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
