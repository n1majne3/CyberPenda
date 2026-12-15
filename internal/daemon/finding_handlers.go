package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/projectinterface"
	"pentest/internal/report"
)

func (server *Server) registerFindingV2Routes() {
	server.mux.HandleFunc("GET /api/v2/projects/{id}/findings", server.handleListFindingsV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/findings", server.handleCreateFindingV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/findings/export", server.handleExportFindingsV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/findings/{finding_id}", server.handleGetFindingV2)
	server.mux.HandleFunc("PATCH /api/v2/projects/{id}/findings/{finding_id}", server.handleUpdateFindingV2)
	server.mux.HandleFunc("DELETE /api/v2/projects/{id}/findings/{finding_id}", server.handleDeleteFindingV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/findings/{finding_id}/export", server.handleExportFindingV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/findings/{finding_id}/evidence/image", server.handleAttachFindingImageV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/findings/{finding_id}/evidence/{evidence_id}/artifact", server.handleGetFindingImageArtifactV2)
}

type findingListResponse struct {
	Findings []finding.Finding `json:"findings"`
}

func decodeFindingJSON(response http.ResponseWriter, request *http.Request, target any) bool {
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

func writeFindingError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrNotFound), errors.Is(err, finding.ErrNotFound):
		writeError(response, http.StatusNotFound, err.Error())
	case errors.Is(err, finding.ErrInvalidInput), errors.Is(err, finding.ErrTrustedOrigin), errors.Is(err, finding.ErrFactNotFound),
		errors.Is(err, finding.ErrAssetNotFound), errors.Is(err, finding.ErrImmutableEvidence), errors.Is(err, finding.ErrInvalidProjectKind):
		writeError(response, http.StatusBadRequest, err.Error())
	default:
		writeError(response, http.StatusInternalServerError, "Finding operation failed")
	}
}

func operatorFindingOrigin(request *http.Request) finding.Origin {
	actorID := strings.TrimSpace(request.Header.Get(projectinterface.OperatorActorHeader))
	if actorID == "" {
		actorID = "local-operator"
	}
	return finding.Origin{Kind: finding.OriginOperator, ActorID: actorID}
}

func (server *Server) handleOperatorListFindings(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	items, err := server.findings.List(request.Context(), projectID)
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, findingListResponse{Findings: items})
}

func (server *Server) handleOperatorCreateFinding(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	var input finding.Input
	if !decodeFindingJSON(response, request, &input) {
		return
	}
	item, err := server.findings.Create(request.Context(), projectID, input, operatorFindingOrigin(request))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}

func (server *Server) handleOperatorGetFinding(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	item, err := server.findings.Get(request.Context(), projectID, request.PathValue("finding_id"))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleOperatorUpdateFinding(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	var patch finding.Patch
	if !decodeFindingJSON(response, request, &patch) {
		return
	}
	item, err := server.findings.Update(request.Context(), projectID, request.PathValue("finding_id"), patch, operatorFindingOrigin(request))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleOperatorDeleteFinding(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	if err := server.findings.Delete(request.Context(), projectID, request.PathValue("finding_id"), operatorFindingOrigin(request)); err != nil {
		writeFindingError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func findingExportFormat(request *http.Request) (string, bool) {
	format := strings.TrimSpace(request.URL.Query().Get("format"))
	if format == "" {
		format = "markdown"
	}
	return format, format == "markdown" || format == "json"
}

func writeFindingExport(response http.ResponseWriter, export finding.Report, format, name string) {
	filename := name + ".md"
	var raw []byte
	var err error
	if format == "json" {
		filename = name + ".json"
		raw, err = finding.RenderReportJSON(export)
	} else {
		raw = []byte(report.RenderFindingsMarkdown(export))
	}
	if err != nil {
		writeError(response, http.StatusInternalServerError, "Finding export failed")
		return
	}
	if format == "json" {
		response.Header().Set("Content-Type", "application/json; charset=utf-8")
	} else {
		response.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	}
	response.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	response.WriteHeader(http.StatusOK)
	_, _ = response.Write(raw)
}

func (server *Server) exportFindings(response http.ResponseWriter, request *http.Request, projectID, findingID string) {
	format, valid := findingExportFormat(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "format must be markdown or json")
		return
	}
	found, err := server.projects.Get(projectID)
	if err != nil {
		writeFindingError(response, err)
		return
	}
	items := []finding.Finding{}
	name := "findings-" + projectID
	if findingID == "" {
		items, err = server.findings.List(request.Context(), projectID)
	} else {
		var item finding.Finding
		item, err = server.findings.Get(request.Context(), projectID, findingID)
		items = []finding.Finding{item}
		name = "finding-" + findingID
	}
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeFindingExport(response, finding.BuildReport(found, items), format, name)
}

func (server *Server) handleOperatorExportFindings(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.exportFindings(response, request, projectID, "")
}

func (server *Server) handleOperatorExportFinding(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.exportFindings(response, request, projectID, request.PathValue("finding_id"))
}

func (server *Server) authenticateFindingV2(response http.ResponseWriter, request *http.Request) (continuationInterfacePrincipal, finding.Origin, bool) {
	principal, authErr := server.authenticateProjectContinuationInterface(request)
	if authErr != nil {
		writeContinuationInterfaceError(response, authErr)
		return continuationInterfacePrincipal{}, finding.Origin{}, false
	}
	if principal.operator {
		return principal, finding.Origin{Kind: finding.OriginOperator, ActorID: principal.actorID}, true
	}
	return principal, finding.Origin{Kind: finding.OriginRuntime, TaskID: principal.taskID, ContinuationID: principal.continuationID}, true
}

func requireFindingV2WriteAccess(response http.ResponseWriter, principal continuationInterfacePrincipal) bool {
	if principal.operator || principal.grant.Status().IsWriteable() {
		return true
	}
	writeContinuationInterfaceError(response, continuationInterfaceHTTPError("authority_denied", "Continuation Interface capability is closed for new Finding writes", "authority"))
	return false
}

func (server *Server) handleListFindingsV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.authenticateFindingV2(response, request)
	if !ok {
		return
	}
	items, err := server.findings.List(request.Context(), principal.projectID)
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, findingListResponse{Findings: items})
}

func (server *Server) handleCreateFindingV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.authenticateFindingV2(response, request)
	if !ok || !requireFindingV2WriteAccess(response, principal) {
		return
	}
	var input finding.Input
	if !decodeFindingJSON(response, request, &input) {
		return
	}
	item, err := server.findings.Create(request.Context(), principal.projectID, input, origin)
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, item)
}

func (server *Server) handleGetFindingV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.authenticateFindingV2(response, request)
	if !ok {
		return
	}
	item, err := server.findings.Get(request.Context(), principal.projectID, request.PathValue("finding_id"))
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleUpdateFindingV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.authenticateFindingV2(response, request)
	if !ok || !requireFindingV2WriteAccess(response, principal) {
		return
	}
	var patch finding.Patch
	if !decodeFindingJSON(response, request, &patch) {
		return
	}
	item, err := server.findings.Update(request.Context(), principal.projectID, request.PathValue("finding_id"), patch, origin)
	if err != nil {
		writeFindingError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (server *Server) handleDeleteFindingV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.authenticateFindingV2(response, request)
	if !ok || !requireFindingV2WriteAccess(response, principal) {
		return
	}
	if err := server.findings.Delete(request.Context(), principal.projectID, request.PathValue("finding_id"), origin); err != nil {
		writeFindingError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (server *Server) handleExportFindingsV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.authenticateFindingV2(response, request)
	if !ok {
		return
	}
	server.exportFindings(response, request, principal.projectID, "")
}

func (server *Server) handleExportFindingV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.authenticateFindingV2(response, request)
	if !ok {
		return
	}
	server.exportFindings(response, request, principal.projectID, request.PathValue("finding_id"))
}
