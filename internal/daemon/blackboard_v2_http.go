package daemon

import (
	"net/http"
	"strconv"
	"strings"

	"pentest/internal/blackboardv2"
	"pentest/internal/projectinterface"
)

const blackboardV2HTTPInputLimit = 4 << 20

type blackboardV2Principal struct {
	operator       bool
	actorID        string
	projectID      string
	sessionID      string
	taskID         string
	continuationID string
	grant          projectinterface.Grant
}

func (server *Server) registerBlackboardV2Routes() {
	if server.blackboardV2 == nil {
		return
	}
	server.mux.HandleFunc("GET /api/v2/projects/{id}/blackboard/snapshot", server.handleBlackboardV2Snapshot)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/blackboard/health", server.handleBlackboardV2Health)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/blackboard/records/{key}", server.handleBlackboardV2Read)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/blackboard/records/{key}/history", server.handleBlackboardV2History)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/tasks/{task_id}/blackboard/evidence:retain", server.handleDisabledTaskOutputEvidenceRetain)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/reports/pentest", server.handleBlackboardV2PentestReport)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/reports/ctf-solution", server.handleBlackboardV2CTFSolution)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/blackboard/snapshot", server.handleSessionBlackboardV2Snapshot)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/blackboard/health", server.handleSessionBlackboardV2Health)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/blackboard/records/{key}", server.handleSessionBlackboardV2Read)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/blackboard/records/{key}/history", server.handleSessionBlackboardV2History)
}

func isBlackboardV2HTTPTransport(request *http.Request) bool {
	return strings.HasPrefix(request.URL.Path, "/api/v2/projects/") || strings.HasPrefix(request.URL.Path, "/api/v2/sessions/")
}

func (server *Server) authenticateBlackboardV2(request *http.Request) (blackboardV2Principal, *blackboardv2.Error) {
	if request.URL.Query().Get("token") != "" {
		return blackboardV2Principal{}, blackboardV2HTTPError("invalid_schema", "v2 does not accept bearer credentials in query strings", "authorization")
	}
	projectID := strings.TrimSpace(request.PathValue("id"))
	if projectID == "" {
		return blackboardV2Principal{}, blackboardV2HTTPError("invalid_schema", "project id is required", "path.project_id")
	}
	token := projectinterface.BearerToken(request)
	if server.operatorRequest(request) {
		actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
		if actorID == "" {
			actorID = "local-operator"
		}
		return blackboardV2Principal{operator: true, actorID: actorID, projectID: projectID}, nil
	}
	if token == "" {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Continuation Interface capability is required", "authorization")
	}
	if server.projectInterfaceGrants == nil {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Continuation Interface capability is unavailable", "authorization")
	}
	grant, err := server.projectInterfaceGrants.Resolve(request.Context(), token)
	if err != nil {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Continuation Interface capability is invalid", "authorization")
	}
	if !grant.Status().IsReadable() {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Continuation Interface capability is revoked", "authorization")
	}
	if grant.Owner.ProjectID != projectID {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "declared Project does not match Continuation Interface capability", "path.project_id")
	}
	return blackboardV2Principal{projectID: grant.Owner.ProjectID, taskID: grant.Owner.TaskID, continuationID: grant.ContinuationID, grant: grant}, nil
}

func (server *Server) authorizeBlackboardV2Read(request *http.Request, principal blackboardV2Principal) *blackboardv2.Error {
	if principal.operator {
		return nil
	}
	err := server.blackboardV2.AuthorizeContinuationBinding(request.Context(), principal.projectID, principal.taskID, principal.continuationID)
	if err != nil {
		return asBlackboardV2Error(err)
	}
	return nil
}

func (server *Server) handleBlackboardV2Snapshot(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	projection, err := server.blackboardV2.ProjectRuntimeSnapshot(request.Context(), principal.projectID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, projection.Snapshot.Revision, projection.Snapshot)
}

func (server *Server) handleBlackboardV2Health(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	health, err := server.blackboardV2.ProjectSemanticHealth(request.Context(), principal.projectID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, health.Revision, health)
}

func (server *Server) handleBlackboardV2Read(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	detail, err := server.blackboardV2.ReadCurrent(request.Context(), principal.projectID, request.PathValue("key"))
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, detail.Revision, detail)
}

func (server *Server) handleBlackboardV2History(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	limit := 0
	if raw := strings.TrimSpace(request.URL.Query().Get("limit")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			writeBlackboardV2Error(response, blackboardV2HTTPError("invalid_schema", "limit must be an integer", "limit"))
			return
		}
		limit = parsed
	}
	history, err := server.blackboardV2.ReadHistory(request.Context(), principal.projectID, request.PathValue("key"), blackboardv2.HistoryOptions{
		Cursor: request.URL.Query().Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, history.Revision, history)
}
