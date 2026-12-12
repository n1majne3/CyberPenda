package daemon

import (
	"net/http"
	"strings"

	"pentest/internal/blackboardv2"
	"pentest/internal/report"
)

func (server *Server) handleBlackboardV2PentestReport(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	format, formatErr := blackboardV2ReportFormat(request)
	if formatErr != nil {
		writeBlackboardV2Error(response, formatErr)
		return
	}
	projection, revision, err := server.blackboardV2.ProjectPentestReport(request.Context(), principal.projectID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	if format == "json" {
		writeBlackboardV2ConditionalSuccess(response, request, revision, projection)
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, revision, blackboardv2.NewReportMarkdown(report.RenderV2Markdown(projection)))
}

func (server *Server) handleBlackboardV2CTFSolution(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if authErr = server.authorizeBlackboardV2Read(request, principal); authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	format, formatErr := blackboardV2ReportFormat(request)
	if formatErr != nil {
		writeBlackboardV2Error(response, formatErr)
		return
	}
	projection, revision, err := server.blackboardV2.ProjectCTFSolution(request.Context(), principal.projectID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	if format == "json" {
		writeBlackboardV2ConditionalSuccess(response, request, revision, projection)
		return
	}
	writeBlackboardV2ConditionalSuccess(response, request, revision, blackboardv2.NewReportMarkdown(report.RenderCTFV2Markdown(projection)))
}

func blackboardV2ReportFormat(request *http.Request) (string, *blackboardv2.Error) {
	format := strings.TrimSpace(request.URL.Query().Get("format"))
	if format == "" {
		format = "markdown"
	}
	if format != "markdown" && format != "json" {
		return "", blackboardV2HTTPError("invalid_schema", "format must be markdown or json", "format")
	}
	return format, nil
}
