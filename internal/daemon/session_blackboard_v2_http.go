package daemon

import (
	"net/http"
	"strconv"
	"strings"

	"pentest/internal/blackboardv2"
	"pentest/internal/projectinterface"
)

// authenticateSessionBlackboardV2 accepts either daemon operator authority or
// one Session-bound Continuation Interface Grant. Project grants cannot widen
// into Session authority because the owner contract must match the path.
func (server *Server) authenticateSessionBlackboardV2(request *http.Request) (blackboardV2Principal, *blackboardv2.Error) {
	if request.URL.Query().Get("token") != "" {
		return blackboardV2Principal{}, blackboardV2HTTPError("invalid_schema", "v2 does not accept bearer credentials in query strings", "authorization")
	}
	sessionID := strings.TrimSpace(request.PathValue("id"))
	if sessionID == "" {
		return blackboardV2Principal{}, blackboardV2HTTPError("invalid_schema", "session id is required", "path.session_id")
	}
	token := projectinterface.BearerToken(request)
	if server.operatorRequest(request) {
		actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
		if actorID == "" {
			actorID = "local-operator"
		}
		return blackboardV2Principal{operator: true, actorID: actorID, sessionID: sessionID}, nil
	}
	if token == "" || server.projectInterfaceGrants == nil {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Session Continuation Interface capability is required", "authorization")
	}
	grant, err := server.projectInterfaceGrants.Resolve(request.Context(), token)
	if err != nil || !grant.Status().IsReadable() {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "Session Continuation Interface capability is invalid", "authorization")
	}
	if !grant.IsSession() || grant.Owner.SessionID != sessionID {
		return blackboardV2Principal{}, blackboardV2HTTPError("authority_denied", "declared Session does not match Continuation Interface capability", "path.session_id")
	}
	return blackboardV2Principal{sessionID: sessionID, continuationID: grant.ContinuationID, grant: grant}, nil
}

func (server *Server) authorizeSessionBlackboardV2Read(request *http.Request, principal blackboardV2Principal) *blackboardv2.Error {
	if principal.operator {
		return nil
	}
	err := server.blackboardV2.AuthorizeSessionContinuationBinding(request.Context(), principal.sessionID, principal.continuationID)
	if err != nil {
		return asBlackboardV2Error(err)
	}
	return nil
}

func (server *Server) handleSessionBlackboardV2Snapshot(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateSessionBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeSessionBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	projection, err := server.blackboardV2.SessionRuntimeSnapshotProjection(request.Context(), principal.sessionID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, projection.Snapshot.Revision, projection.Snapshot)
}

func (server *Server) handleSessionBlackboardV2Health(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateSessionBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeSessionBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	health, err := server.blackboardV2.SessionSemanticHealth(request.Context(), principal.sessionID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, health.Revision, health)
}

func (server *Server) handleSessionBlackboardV2Read(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateSessionBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeSessionBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	detail, err := server.blackboardV2.ReadSessionCurrent(request.Context(), principal.sessionID, request.PathValue("key"))
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, detail.Revision, detail)
}

func (server *Server) handleSessionBlackboardV2History(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateSessionBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeSessionBlackboardV2Read(request, principal); authErr != nil {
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
	history, err := server.blackboardV2.ReadSessionHistory(request.Context(), principal.sessionID, request.PathValue("key"), blackboardv2.HistoryOptions{
		Cursor: request.URL.Query().Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, history.Revision, history)
}
