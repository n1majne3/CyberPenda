package daemon

import (
	"net/http"
	"strings"

	"pentest/internal/projectinterface"
)

type continuationInterfacePrincipal struct {
	operator       bool
	actorID        string
	projectID      string
	sessionID      string
	taskID         string
	continuationID string
	grant          projectinterface.Grant
}

type continuationInterfaceError struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Path      string         `json:"path,omitempty"`
	Retryable bool           `json:"retryable,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

func (err *continuationInterfaceError) Error() string {
	if err == nil {
		return ""
	}
	return err.Message
}

func isContinuationInterfaceHTTPTransport(request *http.Request) bool {
	return strings.HasPrefix(request.URL.Path, "/api/v2/projects/") || strings.HasPrefix(request.URL.Path, "/api/v2/sessions/")
}

func (server *Server) authenticateProjectContinuationInterface(request *http.Request) (continuationInterfacePrincipal, *continuationInterfaceError) {
	if request.URL.Query().Get("token") != "" {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("invalid_schema", "v2 does not accept bearer credentials in query strings", "authorization")
	}
	projectID := strings.TrimSpace(request.PathValue("id"))
	if projectID == "" {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("invalid_schema", "project id is required", "path.project_id")
	}
	token := projectinterface.BearerToken(request)
	if server.operatorRequest(request) {
		actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
		if actorID == "" {
			actorID = "local-operator"
		}
		return continuationInterfacePrincipal{operator: true, actorID: actorID, projectID: projectID}, nil
	}
	if token == "" {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is required", "authorization")
	}
	if server.projectInterfaceGrants == nil {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is unavailable", "authorization")
	}
	grant, err := server.projectInterfaceGrants.Resolve(request.Context(), token)
	if err != nil {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is invalid", "authorization")
	}
	if !grant.Status().IsReadable() {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is revoked", "authorization")
	}
	if grant.Owner.ProjectID != projectID {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "declared Project does not match Continuation Interface capability", "path.project_id")
	}
	return continuationInterfacePrincipal{projectID: grant.Owner.ProjectID, taskID: grant.Owner.TaskID, continuationID: grant.ContinuationID, grant: grant}, nil
}

func (server *Server) authenticateSessionContinuationInterface(request *http.Request) (continuationInterfacePrincipal, *continuationInterfaceError) {
	if request.URL.Query().Get("token") != "" {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("invalid_schema", "v2 does not accept bearer credentials in query strings", "authorization")
	}
	sessionID := strings.TrimSpace(request.PathValue("id"))
	if sessionID == "" {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("invalid_schema", "session id is required", "path.session_id")
	}
	token := projectinterface.BearerToken(request)
	if server.operatorRequest(request) {
		actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
		if actorID == "" {
			actorID = "local-operator"
		}
		return continuationInterfacePrincipal{operator: true, actorID: actorID, sessionID: sessionID}, nil
	}
	if token == "" || server.projectInterfaceGrants == nil {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Session Continuation Interface capability is required", "authorization")
	}
	grant, err := server.projectInterfaceGrants.Resolve(request.Context(), token)
	if err != nil || !grant.Status().IsReadable() {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "Session Continuation Interface capability is invalid", "authorization")
	}
	if !grant.IsSession() || grant.Owner.SessionID != sessionID {
		return continuationInterfacePrincipal{}, continuationInterfaceHTTPError("authority_denied", "declared Session does not match Continuation Interface capability", "path.session_id")
	}
	return continuationInterfacePrincipal{sessionID: sessionID, continuationID: grant.ContinuationID, grant: grant}, nil
}

func (server *Server) authorizeProjectContinuationInterfaceRead(request *http.Request, principal continuationInterfacePrincipal) *continuationInterfaceError {
	if principal.operator {
		return nil
	}
	if server.projectInterfaceGrants == nil {
		return continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is unavailable", "authorization")
	}
	if err := server.projectInterfaceGrants.AuthorizeContinuationBinding(request.Context(), principal.projectID, principal.taskID, principal.continuationID); err != nil {
		return continuationInterfaceHTTPError("authority_denied", "trusted Continuation does not own this Project interface", "")
	}
	return nil
}

func (server *Server) authorizeSessionContinuationInterfaceRead(request *http.Request, principal continuationInterfacePrincipal) *continuationInterfaceError {
	if principal.operator {
		return nil
	}
	if server.projectInterfaceGrants == nil {
		return continuationInterfaceHTTPError("authority_denied", "Session Continuation Interface capability is unavailable", "authorization")
	}
	if err := server.projectInterfaceGrants.AuthorizeSessionContinuationBinding(request.Context(), principal.sessionID, principal.continuationID); err != nil {
		return continuationInterfaceHTTPError("authority_denied", "trusted Continuation does not own this Session interface", "")
	}
	return nil
}

func continuationInterfaceHTTPError(code, message, path string) *continuationInterfaceError {
	return &continuationInterfaceError{Code: code, Message: message, Path: path, Retryable: code == "storage_busy"}
}

func writeContinuationInterfaceError(response http.ResponseWriter, err *continuationInterfaceError) {
	if err == nil {
		err = continuationInterfaceHTTPError("internal", "unexpected Continuation Interface failure", "internal")
	}
	status := continuationInterfaceHTTPStatus(err)
	response.Header().Set("Cache-Control", "no-store")
	if err.Retryable || err.Code == "storage_busy" {
		response.Header().Set("Retry-After", "1")
	}
	payload := struct {
		Error *continuationInterfaceError `json:"error"`
	}{Error: err}
	writeJSON(response, status, payload)
}

func continuationInterfaceHTTPStatus(err *continuationInterfaceError) int {
	if err == nil {
		return http.StatusInternalServerError
	}
	if err.Retryable || err.Code == "storage_busy" {
		return http.StatusServiceUnavailable
	}
	switch err.Code {
	case "invalid_schema":
		return http.StatusBadRequest
	case "authority_denied":
		if strings.Contains(err.Path, "authorization") {
			return http.StatusUnauthorized
		}
		return http.StatusForbidden
	case "not_found":
		return http.StatusNotFound
	case "closed_continuation":
		return http.StatusGone
	case "version_conflict", "key_conflict", "relationship_conflict", "idempotency_conflict", "finish_conflict":
		return http.StatusConflict
	case "semantic_validation", "project_kind_mismatch":
		return http.StatusUnprocessableEntity
	case "internal":
		return http.StatusInternalServerError
	default:
		return http.StatusUnprocessableEntity
	}
}
