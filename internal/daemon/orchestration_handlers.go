package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"pentest/internal/orchestration"
)

func (server *Server) registerOrchestrationV2Routes() {
	base := "/api/v2/projects/{id}/orchestration"
	server.mux.HandleFunc("GET "+base+"/runs", server.handleOrchestrationRunsV2)
	server.mux.HandleFunc("POST "+base+"/runs", server.handleOrchestrationRunsV2)
	server.mux.HandleFunc("GET "+base+"/runs/{run_id}", server.handleOrchestrationRunV2)
	server.mux.HandleFunc("POST "+base+"/runs/{run_id}/status", server.handleOrchestrationRunStatusV2)
	server.mux.HandleFunc("GET "+base+"/runs/{run_id}/tasks", server.handleOrchestrationTasksV2)
	server.mux.HandleFunc("POST "+base+"/runs/{run_id}/tasks", server.handleOrchestrationTasksV2)
	server.mux.HandleFunc("GET "+base+"/tasks/{task_id}", server.handleOrchestrationTaskV2)
	server.mux.HandleFunc("POST "+base+"/tasks/{task_id}/status", server.handleOrchestrationTaskStatusV2)
	server.mux.HandleFunc("POST "+base+"/tasks/{task_id}/dispatches", server.handleOrchestrationTaskDispatchV2)
	server.mux.HandleFunc("POST "+base+"/dispatches/{dispatch_id}/start", server.handleOrchestrationDispatchStartV2)
	server.mux.HandleFunc("POST "+base+"/dispatches/{dispatch_id}/settle", server.handleOrchestrationDispatchSettleV2)
	server.mux.HandleFunc("GET "+base+"/dispatches", server.handleOrchestrationDispatchesV2)
	server.mux.HandleFunc("GET "+base+"/messages", server.handleOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+base+"/messages", server.handleOrchestrationMessagesV2)
	server.mux.HandleFunc("POST "+base+"/messages/{message_id}/reply", server.handleOrchestrationMessageReplyV2)
	server.mux.HandleFunc("POST "+base+"/messages/{message_id}/read", server.handleOrchestrationMessageReadV2)
	server.mux.HandleFunc("GET "+base+"/gates", server.handleOrchestrationGatesV2)
	server.mux.HandleFunc("POST "+base+"/gates", server.handleOrchestrationGatesV2)
	server.mux.HandleFunc("POST "+base+"/gates/{gate_id}/decision", server.handleOrchestrationGateDecisionV2)
	server.mux.HandleFunc("GET "+base+"/attention", server.handleOrchestrationAttentionV2)
	server.mux.HandleFunc("POST "+base+"/attention/{item_id}/dismiss", server.handleOrchestrationAttentionDismissV2)
}

func (server *Server) orchestrationActor(response http.ResponseWriter, request *http.Request, write bool) (orchestration.Actor, bool) {
	principal, err := server.authenticateBlackboardV2(request, false)
	if err != nil {
		writeError(response, http.StatusUnauthorized, err.Error())
		return orchestration.Actor{}, false
	}
	if write && !principal.operator && !principal.grant.Status().IsWriteable() {
		writeError(response, http.StatusForbidden, "continuation interface grant is not writeable")
		return orchestration.Actor{}, false
	}
	if principal.operator {
		return orchestration.Actor{Kind: "operator", ActorID: principal.actorID}, true
	}
	return orchestration.Actor{Kind: "runtime", ActorID: principal.actorID, TaskID: principal.taskID, ContinuationID: principal.continuationID}, true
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
	case errors.Is(err, orchestration.ErrGateRequired):
		writeError(response, http.StatusConflict, "approved asset gate is required")
	case errors.Is(err, orchestration.ErrOutOfScope):
		writeError(response, http.StatusConflict, "asset is not currently in Scope")
	default:
		writeError(response, http.StatusInternalServerError, err.Error())
	}
}
func decodeOrchestrationBody(response http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(response, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
func projectID(request *http.Request) string { return request.PathValue("id") }

func (server *Server) handleOrchestrationRunsV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	if request.Method == http.MethodGet {
		runs, err := server.orchestration.ListRuns(request.Context(), projectID(request))
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Runs []orchestration.Run `json:"runs"`
		}{runs})
		return
	}
	var input orchestration.RunInput
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	run, err := server.orchestration.CreateRun(request.Context(), projectID(request), input, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, run)
}
func (server *Server) handleOrchestrationRunV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, false); !ok {
		return
	}
	run, err := server.orchestration.GetRun(request.Context(), projectID(request), request.PathValue("run_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, run)
}
func (server *Server) handleOrchestrationRunStatusV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	var input struct {
		Status string `json:"status"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	run, err := server.orchestration.SetRunStatus(request.Context(), projectID(request), request.PathValue("run_id"), input.Status)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, run)
}

func (server *Server) handleOrchestrationTasksV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, request.Method == http.MethodPost)
	if !ok {
		return
	}
	runID := request.PathValue("run_id")
	if request.Method == http.MethodGet {
		ready := request.URL.Query().Get("ready") == "true"
		tasks, err := server.orchestration.ListTasks(request.Context(), projectID(request), runID, ready)
		if err != nil {
			orchestrationError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, struct {
			Tasks []orchestration.Task `json:"tasks"`
		}{tasks})
		return
	}
	var input orchestration.TaskInput
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	task, err := server.orchestration.CreateTask(request.Context(), projectID(request), runID, input, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, task)
}
func (server *Server) handleOrchestrationTaskV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, false); !ok {
		return
	}
	task, err := server.orchestration.GetTask(request.Context(), projectID(request), request.PathValue("task_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, task)
}
func (server *Server) handleOrchestrationTaskStatusV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	var input struct {
		Status string `json:"status"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	task, err := server.orchestration.SetTaskStatus(request.Context(), projectID(request), request.PathValue("task_id"), input.Status)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, task)
}
func (server *Server) handleOrchestrationTaskDispatchV2(response http.ResponseWriter, request *http.Request) {
	actor, ok := server.orchestrationActor(response, request, true)
	if !ok {
		return
	}
	var input orchestration.DispatchInput
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	dispatch, err := server.orchestration.CreateDispatch(request.Context(), projectID(request), request.PathValue("task_id"), input, actor)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, dispatch)
}
func (server *Server) handleOrchestrationDispatchesV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, false); !ok {
		return
	}
	items, err := server.orchestration.ListDispatches(request.Context(), projectID(request))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, struct {
		Dispatches []orchestration.Dispatch `json:"dispatches"`
	}{items})
}
func (server *Server) handleOrchestrationDispatchStartV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	item, err := server.orchestration.StartDispatch(request.Context(), projectID(request), request.PathValue("dispatch_id"))
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}
func (server *Server) handleOrchestrationDispatchSettleV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, true); !ok {
		return
	}
	var input struct {
		Outcome string `json:"outcome"`
		Summary string `json:"summary"`
	}
	if err := decodeOrchestrationBody(response, request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	item, err := server.orchestration.SettleDispatch(request.Context(), projectID(request), request.PathValue("dispatch_id"), input.Outcome, input.Summary)
	if err != nil {
		orchestrationError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}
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
