package daemon

import (
	"net/http"

	"pentest/internal/finding"
)

func (server *Server) handleOperatorGetReportDocument(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.getReportDocument(response, request, projectID)
	}
}

func (server *Server) handleOperatorPutReportDocument(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.putReportDocument(response, request, projectID, operatorFindingOrigin(request))
	}
}

func (server *Server) handleOperatorPreviewReport(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.previewReport(response, request, projectID)
	}
}

func (server *Server) handleOperatorRenderReport(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.renderReport(response, request, projectID, operatorFindingOrigin(request))
	}
}

func (server *Server) handleOperatorImportNessusReport(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.importNessusReport(response, request, projectID, operatorFindingOrigin(request))
	}
}

func (server *Server) handleOperatorListReportSnapshots(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.listReportSnapshots(response, request, projectID)
	}
}

func (server *Server) handleOperatorDownloadReportSnapshot(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if server.requireProject(response, projectID) {
		server.downloadReportSnapshot(response, request, projectID)
	}
}

func (server *Server) reportPrincipal(response http.ResponseWriter, request *http.Request) (continuationInterfacePrincipal, finding.Origin, bool) {
	return server.authenticateFindingV2(response, request)
}

func (server *Server) handleGetReportDocumentV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.reportPrincipal(response, request)
	if ok {
		server.getReportDocument(response, request, principal.projectID)
	}
}

func (server *Server) handlePutReportDocumentV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.reportPrincipal(response, request)
	if ok && requireFindingV2WriteAccess(response, principal) {
		server.putReportDocument(response, request, principal.projectID, origin)
	}
}

func (server *Server) handlePreviewReportV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.reportPrincipal(response, request)
	if ok {
		server.previewReport(response, request, principal.projectID)
	}
}

func (server *Server) handleRenderReportV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.reportPrincipal(response, request)
	if ok && requireFindingV2WriteAccess(response, principal) {
		server.renderReport(response, request, principal.projectID, origin)
	}
}

func (server *Server) handleImportNessusReportV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.reportPrincipal(response, request)
	if ok && requireFindingV2WriteAccess(response, principal) {
		server.importNessusReport(response, request, principal.projectID, origin)
	}
}

func (server *Server) handleListReportSnapshotsV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.reportPrincipal(response, request)
	if ok {
		server.listReportSnapshots(response, request, principal.projectID)
	}
}

func (server *Server) handleDownloadReportSnapshotV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.reportPrincipal(response, request)
	if ok {
		server.downloadReportSnapshot(response, request, principal.projectID)
	}
}
