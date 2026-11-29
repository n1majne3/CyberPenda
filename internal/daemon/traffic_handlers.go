package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/projectinterface"
	"pentest/internal/traffic"
)

func (server *Server) registerTrafficV2Routes() {
	server.mux.HandleFunc("GET /api/v2/projects/{id}/traffic/exchanges", server.handleListTrafficV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/traffic/exchanges", server.handleRecordTrafficV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/traffic/exchanges/{exchange_id}", server.handleGetTrafficV2)
	server.mux.HandleFunc("DELETE /api/v2/projects/{id}/traffic/exchanges/{exchange_id}", server.handleDeleteTrafficV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/traffic/policy", server.handleGetTrafficPolicyV2)
	server.mux.HandleFunc("PUT /api/v2/projects/{id}/traffic/policy", server.handlePutTrafficPolicyV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/traffic/exchanges/{exchange_id}/finding-evidence", server.handleTrafficFindingEvidenceV2)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/traffic/exchanges", server.handleListSessionTrafficV2)
	server.mux.HandleFunc("POST /api/v2/sessions/{id}/traffic/exchanges", server.handleRecordSessionTrafficV2)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/traffic/exchanges/{exchange_id}", server.handleGetSessionTrafficV2)
	server.mux.HandleFunc("DELETE /api/v2/sessions/{id}/traffic/exchanges/{exchange_id}", server.handleDeleteSessionTrafficV2)
	server.mux.HandleFunc("GET /api/v2/sessions/{id}/traffic/policy", server.handleGetSessionTrafficPolicyV2)
	server.mux.HandleFunc("PUT /api/v2/sessions/{id}/traffic/policy", server.handlePutSessionTrafficPolicyV2)
}

type trafficListResponse struct {
	Exchanges []traffic.Exchange `json:"exchanges"`
}

func decodeTrafficJSON(response http.ResponseWriter, request *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeTrafficError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrNotFound), errors.Is(err, traffic.ErrNotFound), errors.Is(err, traffic.ErrSessionNotFound):
		writeError(response, http.StatusNotFound, err.Error())
	case errors.Is(err, traffic.ErrInvalidInput), errors.Is(err, traffic.ErrTrustedOrigin), errors.Is(err, traffic.ErrAssetNotFound):
		writeError(response, http.StatusBadRequest, err.Error())
	default:
		writeError(response, http.StatusInternalServerError, "HTTP traffic operation failed")
	}
}

func operatorTrafficOrigin(request *http.Request) traffic.Origin {
	actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
	if actorID == "" {
		actorID = "local-operator"
	}
	return traffic.Origin{Kind: traffic.OriginOperator, ActorID: actorID}
}

func authenticateTrafficProjectV2(server *Server, response http.ResponseWriter, request *http.Request) (blackboardV2Principal, traffic.Origin, bool) {
	principal, authErr := server.authenticateBlackboardV2(request, false)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr, nil)
		return blackboardV2Principal{}, traffic.Origin{}, false
	}
	if principal.operator {
		return principal, traffic.Origin{Kind: traffic.OriginOperator, ActorID: principal.actorID}, true
	}
	return principal, traffic.Origin{Kind: traffic.OriginRuntime, ActorID: principal.grant.ActorID, TaskID: principal.taskID, ContinuationID: principal.continuationID}, true
}

func authenticateTrafficSessionV2(server *Server, response http.ResponseWriter, request *http.Request) (blackboardV2Principal, traffic.Origin, bool) {
	principal, authErr := server.authenticateSessionBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr, nil)
		return blackboardV2Principal{}, traffic.Origin{}, false
	}
	if principal.operator {
		return principal, traffic.Origin{Kind: traffic.OriginOperator, ActorID: principal.actorID}, true
	}
	return principal, traffic.Origin{Kind: traffic.OriginRuntime, ActorID: principal.grant.ActorID, SessionID: principal.sessionID, ContinuationID: principal.continuationID}, true
}

func requireTrafficWriteAccess(response http.ResponseWriter, principal blackboardV2Principal) bool {
	if principal.operator || principal.grant.AllowsWrite() {
		return true
	}
	writeBlackboardV2Error(response, blackboardV2HTTPError("authority_denied", "Continuation Interface capability is closed for new HTTP traffic writes", "authority"), nil)
	return false
}

func requireTrafficOperator(response http.ResponseWriter, principal blackboardV2Principal) bool {
	if principal.operator {
		return true
	}
	writeBlackboardV2Error(response, blackboardV2HTTPError("authority_denied", "HTTP traffic policy and deletion require operator authority", "authority"), nil)
	return false
}

func parseTrafficFilter(response http.ResponseWriter, request *http.Request) (traffic.ListFilter, bool) {
	filter := traffic.ListFilter{
		Query: request.URL.Query().Get("q"), Method: request.URL.Query().Get("method"),
		OwnerKind: request.URL.Query().Get("owner_kind"), AssetID: request.URL.Query().Get("asset_id"),
	}
	for _, item := range []struct {
		name   string
		target *int
	}{
		{"status", &filter.Status}, {"status_class", &filter.StatusClass}, {"limit", &filter.Limit},
	} {
		raw := strings.TrimSpace(request.URL.Query().Get(item.name))
		if raw == "" {
			continue
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(response, http.StatusBadRequest, item.name+" must be an integer")
			return filter, false
		}
		*item.target = parsed
	}
	return filter, true
}

func writeTrafficRecordResult(response http.ResponseWriter, result traffic.RecordResult) {
	status := http.StatusOK
	if result.Disposition == traffic.DispositionRecorded {
		status = http.StatusCreated
	}
	writeJSON(response, status, result)
}

func (server *Server) recordProjectTraffic(response http.ResponseWriter, request *http.Request, projectID string, origin traffic.Origin) {
	var input traffic.ExchangeInput
	if !decodeTrafficJSON(response, request, &input) {
		return
	}
	result, err := server.traffic.RecordProject(request.Context(), projectID, input, origin)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeTrafficRecordResult(response, result)
}

func (server *Server) handleOperatorListTraffic(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	filter, ok := parseTrafficFilter(response, request)
	if !ok {
		return
	}
	items, err := server.traffic.ListProject(request.Context(), projectID, filter)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, trafficListResponse{Exchanges: items})
}

func (server *Server) handleOperatorRecordTraffic(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.recordProjectTraffic(response, request, projectID, operatorTrafficOrigin(request))
}

func (server *Server) handleOperatorGetTraffic(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	item, err := server.traffic.GetProject(request.Context(), projectID, request.PathValue("exchange_id"))
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleOperatorDeleteTraffic(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	if err := server.traffic.DeleteProject(request.Context(), projectID, request.PathValue("exchange_id")); err != nil {
		writeTrafficError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (server *Server) handleOperatorGetTrafficPolicy(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	policy, err := server.traffic.Policy(request.Context(), traffic.PolicyProject, projectID)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, policy)
}

func (server *Server) putTrafficPolicy(response http.ResponseWriter, request *http.Request, ownerKind, ownerID string) {
	var input struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeTrafficJSON(response, request, &input) {
		return
	}
	policy, err := server.traffic.SetPolicy(request.Context(), ownerKind, ownerID, input.Enabled, operatorTrafficOrigin(request))
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, policy)
}

func (server *Server) handleOperatorPutTrafficPolicy(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.putTrafficPolicy(response, request, traffic.PolicyProject, projectID)
}

func (server *Server) handleListTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok {
		return
	}
	filter, valid := parseTrafficFilter(response, request)
	if !valid {
		return
	}
	items, err := server.traffic.ListProject(request.Context(), principal.projectID, filter)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, trafficListResponse{Exchanges: items})
}

func (server *Server) handleRecordTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok || !requireTrafficWriteAccess(response, principal) {
		return
	}
	server.recordProjectTraffic(response, request, principal.projectID, origin)
}

func (server *Server) handleGetTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok {
		return
	}
	item, err := server.traffic.GetProject(request.Context(), principal.projectID, request.PathValue("exchange_id"))
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleDeleteTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok || !requireTrafficOperator(response, principal) {
		return
	}
	if err := server.traffic.DeleteProject(request.Context(), principal.projectID, request.PathValue("exchange_id")); err != nil {
		writeTrafficError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (server *Server) handleGetTrafficPolicyV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok {
		return
	}
	policy, err := server.traffic.Policy(request.Context(), traffic.PolicyProject, principal.projectID)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, policy)
}

func (server *Server) handlePutTrafficPolicyV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok || !requireTrafficOperator(response, principal) {
		return
	}
	server.putTrafficPolicy(response, request, traffic.PolicyProject, principal.projectID)
}

func findingEvidenceInputs(items []finding.Evidence) []finding.EvidenceInput {
	inputs := make([]finding.EvidenceInput, 0, len(items)+1)
	for _, item := range items {
		inputs = append(inputs, finding.EvidenceInput{
			ID: item.ID, ArtifactType: item.ArtifactType, Summary: item.Summary, MediaType: item.MediaType,
			ArtifactRef: item.ArtifactRef, SHA256: item.SHA256, Size: item.Size, CapturedAt: item.CapturedAt, Snapshot: item.Snapshot,
		})
	}
	return inputs
}

func trafficFindingOrigin(origin traffic.Origin) finding.Origin {
	if origin.Kind == traffic.OriginRuntime {
		return finding.Origin{Kind: finding.OriginRuntime, ActorID: origin.ActorID, TaskID: origin.TaskID, ContinuationID: origin.ContinuationID}
	}
	return finding.Origin{Kind: finding.OriginOperator, ActorID: origin.ActorID}
}

func (server *Server) linkTrafficEvidence(response http.ResponseWriter, request *http.Request, projectID string, origin traffic.Origin) {
	var input struct {
		FindingID string `json:"finding_id"`
		Summary   string `json:"summary,omitempty"`
	}
	if !decodeTrafficJSON(response, request, &input) {
		return
	}
	exchange, err := server.traffic.GetProject(request.Context(), projectID, request.PathValue("exchange_id"))
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	item, err := server.findings.Get(request.Context(), projectID, strings.TrimSpace(input.FindingID))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	snapshot, digest, size, err := traffic.RenderEvidenceSnapshot(exchange)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	summary := strings.TrimSpace(input.Summary)
	if summary == "" {
		summary = fmt.Sprintf("HTTP %s %s returned %d", exchange.Method, exchange.Host, exchange.ResponseStatus)
	}
	evidence := findingEvidenceInputs(item.Evidence)
	evidence = append(evidence, finding.EvidenceInput{
		ID: "traffic-" + exchange.ID, ArtifactType: traffic.EvidenceArtifactType, Summary: summary, MediaType: "application/json",
		ArtifactRef: "traffic://projects/" + projectID + "/exchanges/" + exchange.ID,
		SHA256:      digest, Size: size, CapturedAt: exchange.CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"), Snapshot: snapshot,
	})
	updated, err := server.findings.Update(request.Context(), projectID, item.ID, finding.Patch{Evidence: &evidence}, trafficFindingOrigin(origin))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, updated)
}

func (server *Server) handleOperatorTrafficFindingEvidence(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.linkTrafficEvidence(response, request, projectID, operatorTrafficOrigin(request))
}

func (server *Server) handleTrafficFindingEvidenceV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := authenticateTrafficProjectV2(server, response, request)
	if !ok || !requireTrafficWriteAccess(response, principal) {
		return
	}
	server.linkTrafficEvidence(response, request, principal.projectID, origin)
}

func (server *Server) handleListSessionTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok {
		return
	}
	filter, valid := parseTrafficFilter(response, request)
	if !valid {
		return
	}
	items, err := server.traffic.ListSession(request.Context(), principal.sessionID, filter)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, trafficListResponse{Exchanges: items})
}

func (server *Server) handleRecordSessionTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok || !requireTrafficWriteAccess(response, principal) {
		return
	}
	var input traffic.ExchangeInput
	if !decodeTrafficJSON(response, request, &input) {
		return
	}
	result, err := server.traffic.RecordSession(request.Context(), principal.sessionID, input, origin)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeTrafficRecordResult(response, result)
}

func (server *Server) handleGetSessionTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok {
		return
	}
	item, err := server.traffic.GetSession(request.Context(), principal.sessionID, request.PathValue("exchange_id"))
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleDeleteSessionTrafficV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok || !requireTrafficOperator(response, principal) {
		return
	}
	if err := server.traffic.DeleteSession(request.Context(), principal.sessionID, request.PathValue("exchange_id")); err != nil {
		writeTrafficError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (server *Server) handleGetSessionTrafficPolicyV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok {
		return
	}
	policy, err := server.traffic.Policy(request.Context(), traffic.PolicySession, principal.sessionID)
	if err != nil {
		writeTrafficError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, policy)
}

func (server *Server) handlePutSessionTrafficPolicyV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := authenticateTrafficSessionV2(server, response, request)
	if !ok || !requireTrafficOperator(response, principal) {
		return
	}
	server.putTrafficPolicy(response, request, traffic.PolicySession, principal.sessionID)
}
