package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"pentest/internal/execution"
	"pentest/internal/projectinterface"
)

const executionHTTPInputLimit = 256 << 10

func (server *Server) registerExecutionRoutes() {
	if server.executions == nil {
		return
	}
	server.mux.HandleFunc("POST /api/v2/projects/{id}/tasks/{task_id}/executions", server.handleExecutionCreate)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/tasks/{task_id}/executions/{execution_id}", server.handleExecutionGet)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/tasks/{task_id}/executions/{execution_id}/cancel", server.handleExecutionCancel)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/tasks/{task_id}/executions/{execution_id}/events", server.handleExecutionEvent)
	server.mux.HandleFunc("POST /api/v2/sessions/{id}/executions", server.handleExecutionCreate)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/executions/{execution_id}", server.handleExecutionGet)
	server.mux.HandleFunc("POST /api/v2/sessions/{id}/executions/{execution_id}/cancel", server.handleExecutionCancel)
	server.mux.HandleFunc("POST /api/v2/sessions/{id}/executions/{execution_id}/events", server.handleExecutionEvent)
}

func executionPathMatchesGrant(request *http.Request, grant projectinterface.Grant) bool {
	if grant.Owner.IsTask() {
		return strings.TrimSpace(request.PathValue("id")) == grant.Owner.ProjectID &&
			strings.TrimSpace(request.PathValue("task_id")) == grant.Owner.TaskID
	}
	return grant.Owner.IsSession() && strings.TrimSpace(request.PathValue("id")) == grant.Owner.SessionID
}

func (server *Server) authenticateExecutionWithWriter(response http.ResponseWriter, request *http.Request) (projectinterface.Grant, bool) {
	token := projectinterface.BearerToken(request)
	if token == "" || server.projectInterfaceGrants == nil {
		writeError(response, http.StatusUnauthorized, "Continuation Interface capability is required")
		return projectinterface.Grant{}, false
	}
	grant, err := server.projectInterfaceGrants.Resolve(request.Context(), token)
	if err != nil || !grant.Status().IsReadable() {
		writeError(response, http.StatusUnauthorized, "Continuation Interface capability is invalid")
		return projectinterface.Grant{}, false
	}
	if !executionPathMatchesGrant(request, grant) {
		writeError(response, http.StatusForbidden, "declared Runtime owner does not match Continuation Interface capability")
		return projectinterface.Grant{}, false
	}
	return grant, true
}

func executionOwner(grant projectinterface.Grant) (string, string) {
	if grant.Owner.IsTask() {
		return execution.OwnerKindTask, grant.Owner.TaskID
	}
	return execution.OwnerKindSession, grant.Owner.SessionID
}

func writeExecutionServiceError(response http.ResponseWriter, err error) {
	switch {
	case execution.IsValidation(err):
		writeError(response, http.StatusBadRequest, err.Error())
	case errors.Is(err, execution.ErrNotFound):
		writeError(response, http.StatusNotFound, "execution handle not found")
	case errors.Is(err, execution.ErrConflict):
		writeError(response, http.StatusConflict, "execution handle lifecycle conflict")
	default:
		writeError(response, http.StatusInternalServerError, "execution service failed")
	}
}

func (server *Server) handleExecutionCreate(response http.ResponseWriter, request *http.Request) {
	grant, ok := server.authenticateExecutionWithWriter(response, request)
	if !ok {
		return
	}
	if !grant.Status().IsWriteable() {
		writeError(response, http.StatusForbidden, "Continuation Interface capability is closed")
		return
	}
	var input execution.CreateInput
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, executionHTTPInputLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid execution request")
		return
	}
	ownerKind, ownerID := executionOwner(grant)
	record, err := server.executions.Create(request.Context(), ownerKind, ownerID, grant.ContinuationID, input)
	if err != nil {
		writeExecutionServiceError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, record)
}

func (server *Server) executionRecordForRequest(response http.ResponseWriter, request *http.Request, grant projectinterface.Grant) (execution.Record, bool) {
	record, err := server.executions.Get(request.Context(), request.PathValue("execution_id"))
	if err != nil {
		writeExecutionServiceError(response, err)
		return execution.Record{}, false
	}
	ownerKind, ownerID := executionOwner(grant)
	if record.OwnerKind != ownerKind || record.OwnerID != ownerID || record.ContinuationID != grant.ContinuationID {
		writeError(response, http.StatusNotFound, "execution handle not found")
		return execution.Record{}, false
	}
	return record, true
}

func (server *Server) handleExecutionGet(response http.ResponseWriter, request *http.Request) {
	grant, ok := server.authenticateExecutionWithWriter(response, request)
	if !ok {
		return
	}
	record, ok := server.executionRecordForRequest(response, request, grant)
	if !ok {
		return
	}
	writeJSON(response, http.StatusOK, record)
}

func (server *Server) handleExecutionCancel(response http.ResponseWriter, request *http.Request) {
	grant, ok := server.authenticateExecutionWithWriter(response, request)
	if !ok {
		return
	}
	record, ok := server.executionRecordForRequest(response, request, grant)
	if !ok {
		return
	}
	updated, err := server.executions.RequestCancel(request.Context(), record.ID, "runtime requested cancellation")
	if err != nil {
		writeExecutionServiceError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, updated)
}

func (server *Server) handleExecutionEvent(response http.ResponseWriter, request *http.Request) {
	grant, ok := server.authenticateExecutionWithWriter(response, request)
	if !ok {
		return
	}
	record, ok := server.executionRecordForRequest(response, request, grant)
	if !ok {
		return
	}
	var input execution.EventInput
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, executionHTTPInputLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid execution event")
		return
	}
	updated, err := server.executions.ApplyEvent(request.Context(), record.ID, input)
	if err != nil {
		writeExecutionServiceError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, updated)
}
