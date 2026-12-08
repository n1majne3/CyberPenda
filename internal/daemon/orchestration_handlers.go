package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"pentest/internal/auditor"
	"pentest/internal/orchestration"
)

func (server *Server) registerOrchestrationV2Routes() {
	base := "/api/v2/projects/{id}/orchestration"
	server.mux.HandleFunc("GET "+base+"/messages", server.handleOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+base+"/messages", server.handleOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+base+"/messages/{message_id}/reply", server.handleOrchestrationMessageReplyV2)
	server.mux.HandleFunc("POST "+base+"/messages/{message_id}/read", server.handleOrchestrationMessageReadV2)
	server.mux.HandleFunc("GET "+base+"/gates", server.handleOrchestrationGatesV2)
	server.mux.HandleFunc("POST "+base+"/gates", server.handleOrchestrationGatesV2)
	server.mux.HandleFunc("POST "+base+"/gates/{gate_id}/decision", server.handleOrchestrationGateDecisionV2)
	server.mux.HandleFunc("GET "+base+"/attention", server.handleOrchestrationAttentionV2)
	server.mux.HandleFunc("POST "+base+"/attention/{item_id}/dismiss", server.handleOrchestrationAttentionDismissV2)
	server.mux.HandleFunc("POST "+base+"/audit", server.handleOrchestrationAuditV2)
	server.mux.HandleFunc("GET "+base+"/claims", server.handleOrchestrationClaimsV2)
	server.mux.HandleFunc("POST "+base+"/claims", server.handleOrchestrationClaimsV2)
	server.mux.HandleFunc("POST "+base+"/claims/{objective_key}/release", server.handleOrchestrationClaimReleaseV2)
	sessionBase := "/api/v2/sessions/{id}/orchestration"
	server.mux.HandleFunc("GET "+sessionBase+"/messages", server.handleSessionOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+sessionBase+"/messages", server.handleSessionOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+sessionBase+"/messages/{message_id}/reply", server.handleSessionOrchestrationMessageReplyV2)
	server.mux.HandleFunc("GET "+sessionBase+"/gates", server.handleSessionOrchestrationGatesV2)
	server.mux.HandleFunc("POST "+sessionBase+"/gates", server.handleSessionOrchestrationGatesV2)
}

func (server *Server) orchestrationActor(response http.ResponseWriter, request *http.Request, write bool) (orchestration.Actor, bool) {
	principal, err := server.authenticateBlackboardV2(request, false)
	if err != nil {
		writeError(response, http.StatusUnauthorized, err.Error())
		return orchestration.Actor{}, false
	}
	if write && !principal.operator && !principal.grant.AllowsWrite() {
		writeError(response, http.StatusForbidden, "continuation interface grant is not writeable")
		return orchestration.Actor{}, false
	}
	if principal.operator {
		return orchestration.Actor{Kind: "operator", ActorID: principal.actorID}, true
	}
	return orchestration.Actor{Kind: "runtime", ActorID: principal.grant.ActorID, TaskID: principal.taskID, ContinuationID: principal.continuationID}, true
}
func (server *Server) orchestrationSessionActor(response http.ResponseWriter, request *http.Request, write bool) (orchestration.Actor, bool) {
	principal, err := server.authenticateSessionBlackboardV2(request)
	if err != nil {
		writeError(response, http.StatusUnauthorized, err.Error())
		return orchestration.Actor{}, false
	}
	if write && !principal.operator && !principal.grant.AllowsWrite() {
		writeError(response, http.StatusForbidden, "continuation interface grant is not writeable")
		return orchestration.Actor{}, false
	}
	if principal.operator {
		return orchestration.Actor{Kind: "operator", ActorID: principal.actorID}, true
	}
	return orchestration.Actor{Kind: "runtime", ActorID: principal.grant.ActorID, SessionID: principal.sessionID, ContinuationID: principal.continuationID}, true
}
func sessionOrchestrationProjectID(response http.ResponseWriter, request *http.Request) (string, bool) {
	projectID := strings.TrimSpace(request.URL.Query().Get("project_id"))
	if projectID == "" {
		writeError(response, http.StatusBadRequest, "project_id query parameter is required")
		return "", false
	}
	return projectID, true
}

func (server *Server) orchestrationOperator(response http.ResponseWriter, request *http.Request) (orchestration.Actor, bool) {
	actor, ok := server.orchestrationActor(response, request, true)
	if !ok {
		return actor, false
	}
	if actor.Kind != "operator" {
		writeError(response, http.StatusForbidden, "operator authority is required")
		return actor, false
	}
	return actor, true
}
func orchestrationError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, orchestration.ErrNotFound):
		writeError(response, http.StatusNotFound, "orchestration record not found")
	case errors.Is(err, orchestration.ErrInvalidInput):
		writeError(response, http.StatusBadRequest, "invalid orchestration input")
	case errors.Is(err, orchestration.ErrConflict):
		writeError(response, http.StatusConflict, "orchestration state conflict")
	case errors.Is(err, orchestration.ErrOutOfScope):
		writeError(response, http.StatusConflict, "asset is not currently in Scope")
	default:
		writeError(response, http.StatusInternalServerError, "orchestration operation failed")
	}
}
func decodeOrchestrationBody(response http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(response, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
func projectID(request *http.Request) string { return request.PathValue("id") }

func (server *Server) handleOrchestrationMessagesV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	if request.Method == http.MethodGet {
		items, err := server.orchestration.ListMessages(request.Context(), projectID(request))
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Messages []orchestration.Message `json:"messages"`
		}{items})
		return
	}
	var input orchestration.MessageInput
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	item, err := server.orchestration.CreateMessage(request.Context(), projectID(request), input, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}
func (server *Server) handleOrchestrationMessageReplyV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, true)
	if !ok {
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil || strings.TrimSpace(input.Body) == "" {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	item, err := server.orchestration.ReplyMessage(request.Context(), projectID(request), request.PathValue("message_id"), input.Body, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}
func (server *Server) handleOrchestrationMessageReadV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	item, err := server.orchestration.ReadMessage(request.Context(), projectID(request), request.PathValue("message_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}
func (server *Server) handleOrchestrationGatesV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	if request.Method == http.MethodGet {
		items, err := server.orchestration.ListGates(request.Context(), projectID(request))
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Gates []orchestration.Gate `json:"gates"`
		}{items})
		return
	}
	var input orchestration.GateInput
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	item, err := server.orchestration.CreateGate(request.Context(), projectID(request), input, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}
func (server *Server) handleOrchestrationGateDecisionV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationOperator(response, request)
	if !ok {
		return
	}
	var input struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	item, err := server.orchestration.DecideGate(request.Context(), projectID(request), request.PathValue("gate_id"), input.Decision, input.Note, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}
func (server *Server) handleOrchestrationAttentionV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, false); !ok {
		return
	}
	status := request.URL.Query().Get("status")
	items, err := server.orchestration.ListAttention(request.Context(), projectID(request), status)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, struct {
		Items []orchestration.AttentionItem `json:"items"`
	}{items})
}
func (server *Server) handleOrchestrationAttentionDismissV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationOperator(response, request); !ok {
		return
	}
	item, err := server.orchestration.DismissAttention(request.Context(), projectID(request), request.PathValue("item_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

// handleOrchestrationAuditV2 runs the read-only Auditor for one Project and
// records its hints as attention items. The Auditor reads Blackboard state; it
// never changes records and never dispatches work.
func (server *Server) handleOrchestrationAuditV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	report, err := auditor.NewService(server.db).Report(request.Context(), projectID(request))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	created := 0
	for _, hint := range report.Hints {
		newHint, err := server.orchestration.RecordAuditorHint(request.Context(), projectID(request), hint.SourceID, hint.Title, hint.Summary)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		if newHint {
			created++
		}
	}
	writeJSON(response, http.StatusOK, struct {
		Hints   []auditor.Hint  `json:"hints"`
		NewHint int             `json:"new_hints"`
		Metrics auditor.Metrics `json:"metrics"`
	}{report.Hints, created, report.Metrics})
}

// handleOrchestrationClaimsV2 lists Objective claims or takes one. A claim is
// a time-bounded lease; the database primary key makes racing claims atomic.
func (server *Server) handleOrchestrationClaimsV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	if request.Method == http.MethodGet {
		claims, err := server.orchestration.ListClaims(request.Context(), projectID(request))
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Claims []orchestration.Claim `json:"claims"`
		}{claims})
		return
	}
	var input struct {
		ObjectiveKey string `json:"objective_key"`
		TTLSeconds   int    `json:"ttl_seconds"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	claim, err := server.orchestration.ClaimObjective(request.Context(), projectID(request), input.ObjectiveKey, actor, time.Duration(input.TTLSeconds)*time.Second)
	if errors.Is(err, orchestration.ErrClaimed) {
		writeJSON(response, http.StatusConflict, claim)
		return
	}
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, claim)
}

func (server *Server) handleOrchestrationClaimReleaseV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, true)
	if !ok {
		return
	}
	if err := server.orchestration.ReleaseClaim(request.Context(), projectID(request), request.PathValue("objective_key"), actor); err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, struct {
		Released bool `json:"released"`
	}{true})
}

func constrainSessionMessage(input *orchestration.MessageInput, sessionID string) bool {
	input.TaskID = strings.TrimSpace(input.TaskID)
	input.SessionID = strings.TrimSpace(input.SessionID)
	input.RecipientKind = strings.TrimSpace(input.RecipientKind)
	input.RecipientTaskID = strings.TrimSpace(input.RecipientTaskID)
	input.RecipientSessionID = strings.TrimSpace(input.RecipientSessionID)
	if input.SessionID == "" {
		input.SessionID = sessionID
	}
	if input.SessionID != sessionID {
		return false
	}
	if input.RecipientKind == "session" {
		if input.RecipientSessionID == "" {
			input.RecipientSessionID = sessionID
		}
		return input.RecipientSessionID == sessionID
	}
	return true
}
func (server *Server) handleSessionOrchestrationMessagesV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationSessionActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	projectID, ok := sessionOrchestrationProjectID(response, request)
	if !ok {
		return
	}
	sessionID := request.PathValue("id")
	switch request.Method {
	case http.MethodGet:
		items, err := server.orchestration.ListMessagesForSession(request.Context(), projectID, sessionID)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Messages []orchestration.Message `json:"messages"`
		}{items})
	case http.MethodPost:
		var input orchestration.MessageInput
		if err := decodeOrchestrationBody(response, request, &input); err != nil || !constrainSessionMessage(&input, sessionID) {
			writeError(response, http.StatusBadRequest, "invalid JSON body")
			return
		}
		item, err := server.orchestration.CreateMessage(request.Context(), projectID, input, actor)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusCreated, item)
	default:
		writeError(response, http.StatusMethodNotAllowed, "method not allowed")
	}
}
func (server *Server) handleSessionOrchestrationMessageReplyV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationSessionActor(response, request, true)
	if !ok {
		return
	}
	projectID, ok := sessionOrchestrationProjectID(response, request)
	if !ok {
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil || strings.TrimSpace(input.Body) == "" {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	original, err := server.orchestration.GetMessage(request.Context(), projectID, request.PathValue("message_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	sessionID := request.PathValue("id")
	if original.SessionID != sessionID && original.RecipientSessionID != sessionID && original.SenderSessionID != sessionID {
		writeError(response, http.StatusForbidden, "message does not belong to this Session")
		return
	}
	item, err := server.orchestration.ReplyMessage(request.Context(), projectID, request.PathValue("message_id"), input.Body, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}
func (server *Server) handleSessionOrchestrationGatesV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationSessionActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	projectID, ok := sessionOrchestrationProjectID(response, request)
	if !ok {
		return
	}
	sessionID := request.PathValue("id")
	switch request.Method {
	case http.MethodGet:
		items, err := server.orchestration.ListGatesForSession(request.Context(), projectID, sessionID)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Gates []orchestration.Gate `json:"gates"`
		}{items})
	case http.MethodPost:
		var input orchestration.GateInput
		if err := decodeOrchestrationBody(response, request, &input); err != nil {
			writeError(response, http.StatusBadRequest, "invalid JSON body")
			return
		}
		input.TaskID = strings.TrimSpace(input.TaskID)
		input.SessionID = strings.TrimSpace(input.SessionID)
		if input.SessionID == "" && input.TaskID == "" {
			input.SessionID = sessionID
		}
		if input.SessionID != sessionID || input.TaskID != "" {
			writeError(response, http.StatusBadRequest, "Asset Gate must use this Session")
			return
		}
		item, err := server.orchestration.CreateGate(request.Context(), projectID, input, actor)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusCreated, item)
	default:
		writeError(response, http.StatusMethodNotAllowed, "method not allowed")
	}
}
