package daemon

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/report"
	"pentest/internal/reportimport"
)

func (server *Server) registerReportRoutes() {
	server.mux.HandleFunc("GET /api/projects/{id}/report/document", server.handleOperatorGetReportDocument)
	server.mux.HandleFunc("PUT /api/projects/{id}/report/document", server.handleOperatorPutReportDocument)
	server.mux.HandleFunc("GET /api/projects/{id}/report/preview", server.handleOperatorPreviewReport)
	server.mux.HandleFunc("POST /api/projects/{id}/report/render", server.handleOperatorRenderReport)
	server.mux.HandleFunc("POST /api/projects/{id}/report/import/nessus", server.handleOperatorImportNessusReport)
	server.mux.HandleFunc("GET /api/projects/{id}/report/snapshots", server.handleOperatorListReportSnapshots)
	server.mux.HandleFunc("GET /api/projects/{id}/report/snapshots/{snapshot_id}/download", server.handleOperatorDownloadReportSnapshot)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/report/document", server.handleGetReportDocumentV2)
	server.mux.HandleFunc("PUT /api/v2/projects/{id}/report/document", server.handlePutReportDocumentV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/report/preview", server.handlePreviewReportV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/report/render", server.handleRenderReportV2)
	server.mux.HandleFunc("POST /api/v2/projects/{id}/report/import/nessus", server.handleImportNessusReportV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/report/snapshots", server.handleListReportSnapshotsV2)
	server.mux.HandleFunc("GET /api/v2/projects/{id}/report/snapshots/{snapshot_id}/download", server.handleDownloadReportSnapshotV2)
}

func writeReportError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrNotFound), errors.Is(err, report.ErrSnapshotNotFound):
		writeError(response, http.StatusNotFound, err.Error())
	case errors.Is(err, report.ErrInvalidDocumentInput), errors.Is(err, reportimport.ErrInvalidNessus), errors.Is(err, finding.ErrInvalidInput), errors.Is(err, finding.ErrTrustedOrigin), errors.Is(err, finding.ErrInvalidProjectKind):
		writeError(response, http.StatusBadRequest, err.Error())
	default:
		writeError(response, http.StatusInternalServerError, "Report operation failed")
	}
}

func (server *Server) getReportDocument(response http.ResponseWriter, request *http.Request, projectID string) {
	input, err := server.reports.GetInput(request.Context(), projectID)
	if err != nil {
		writeReportError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, input)
}

func (server *Server) putReportDocument(response http.ResponseWriter, request *http.Request, projectID string, origin finding.Origin) {
	var input report.Input
	if !decodeFindingJSON(response, request, &input) {
		return
	}
	if err := server.reports.PutInput(request.Context(), projectID, input, origin); err != nil {
		writeReportError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, input)
}

func (server *Server) previewReport(response http.ResponseWriter, request *http.Request, projectID string) {
	html, err := server.reports.Preview(request.Context(), projectID)
	if err != nil {
		writeReportError(response, err)
		return
	}
	response.Header().Set("Content-Type", "text/html; charset=utf-8")
	response.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:")
	response.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(response, html)
}

func decodeRenderOptions(response http.ResponseWriter, request *http.Request) (report.RenderOptions, bool) {
	options := report.RenderOptions{PDF: true}
	if request.Body == nil || request.ContentLength == 0 {
		return options, true
	}
	if !decodeFindingJSON(response, request, &options) {
		return options, false
	}
	return options, true
}

func (server *Server) importNessusReport(response http.ResponseWriter, request *http.Request, projectID string, origin finding.Origin) {
	body, err := io.ReadAll(http.MaxBytesReader(response, request.Body, 20<<20))
	if err != nil {
		writeError(response, http.StatusBadRequest, "invalid Nessus report")
		return
	}
	result, err := server.reportImports.ImportNessus(request.Context(), projectID, body, origin)
	if err != nil {
		writeReportError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, result)
}

func (server *Server) renderReport(response http.ResponseWriter, request *http.Request, projectID string, origin finding.Origin) {
	options, ok := decodeRenderOptions(response, request)
	if !ok {
		return
	}
	snapshot, err := server.reports.Render(request.Context(), projectID, origin, options)
	if err != nil {
		writeReportError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, snapshot)
}

func (server *Server) listReportSnapshots(response http.ResponseWriter, request *http.Request, projectID string) {
	items, err := server.reports.ListSnapshots(request.Context(), projectID)
	if err != nil {
		writeReportError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"snapshots": items})
}

func (server *Server) downloadReportSnapshot(response http.ResponseWriter, request *http.Request, projectID string) {
	format := strings.TrimSpace(request.URL.Query().Get("format"))
	if format == "" {
		format = "html"
	}
	name := ""
	contentType := ""
	switch format {
	case "html":
		name, contentType = "report.html", "text/html; charset=utf-8"
	case "json", "document":
		name, contentType = "document.json", "application/json; charset=utf-8"
	case "pdf":
		name, contentType = "report.pdf", "application/pdf"
	default:
		writeError(response, http.StatusBadRequest, "format must be html, json, or pdf")
		return
	}
	snapshotID := request.PathValue("snapshot_id")
	if format == "pdf" {
		snapshot, err := server.reports.GetSnapshot(request.Context(), projectID, snapshotID)
		if err != nil {
			writeReportError(response, err)
			return
		}
		if snapshot.Status != report.SnapshotPDFRendered {
			writeError(response, http.StatusConflict, "Report snapshot has no rendered PDF")
			return
		}
	}
	raw, _, err := server.reports.ReadSnapshotArtifact(request.Context(), projectID, snapshotID, name)
	if err != nil {
		writeReportError(response, err)
		return
	}
	extension := ".html"
	if format == "pdf" {
		extension = ".pdf"
	} else if format == "json" || format == "document" {
		extension = ".json"
	}
	response.Header().Set("Content-Type", contentType)
	response.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "cyberpenda-report-"+snapshotID[:12]+extension))
	if format == "html" {
		response.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:")
	}
	response.WriteHeader(http.StatusOK)
	_, _ = response.Write(raw)
}
