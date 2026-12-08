package daemon

import (
	"net/http"
	"strconv"
	"time"
)

type orchestrationWaitResult struct {
	Changed  bool `json:"changed"`
	WaitedMS int  `json:"waited_ms"`
	FGS      struct {
		Enabled  bool `json:"enabled"`
		Revision int  `json:"revision"`
		Changed  bool `json:"changed"`
	} `json:"fgs"`
	Orchestration struct {
		Revision int  `json:"revision"`
		Changed  bool `json:"changed"`
	} `json:"orchestration"`
}

func optionalRevisionQuery(request *http.Request, name string) (int, bool, bool) {
	raw := request.URL.Query().Get(name)
	if raw == "" {
		return 0, false, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, true, false
	}
	return value, true, true
}

func (server *Server) handleOrchestrationWaitV2(response http.ResponseWriter, request *http.Request) {
	if _, ok := server.orchestrationActor(response, request, false); !ok {
		return
	}
	id := projectID(request)
	found, err := server.projects.Get(id)
	if err != nil {
		writeError(response, http.StatusNotFound, "Project not found")
		return
	}
	fgsAfter, fgsAfterSet, valid := optionalRevisionQuery(request, "fgs_revision")
	if !valid {
		writeError(response, http.StatusBadRequest, "fgs_revision must be a non-negative integer")
		return
	}
	orchestrationAfter, orchestrationAfterSet, valid := optionalRevisionQuery(request, "orchestration_revision")
	if !valid {
		writeError(response, http.StatusBadRequest, "orchestration_revision must be a non-negative integer")
		return
	}
	timeoutMS := 25000
	if raw := request.URL.Query().Get("timeout_ms"); raw != "" {
		timeoutMS, err = strconv.Atoi(raw)
		if err != nil || timeoutMS < 0 || timeoutMS > 30000 {
			writeError(response, http.StatusBadRequest, "timeout_ms must be 0 to 30000")
			return
		}
	}

	fgsEnabled := found.BlackboardProtocol == "fgs"
	started := time.Now()
	deadline := started.Add(time.Duration(timeoutMS) * time.Millisecond)
	initialized := false
	for {
		var result orchestrationWaitResult
		result.FGS.Enabled = fgsEnabled
		if fgsEnabled {
			result.FGS.Revision, err = server.fgs.ProjectRevision(request.Context(), found.ID)
			if err != nil {
				writeError(response, http.StatusInternalServerError, "FGS revision read failed")
				return
			}
		}
		result.Orchestration.Revision, err = server.orchestration.Revision(request.Context(), id)
		if err != nil {
			writeError(response, http.StatusInternalServerError, "orchestration revision read failed")
			return
		}
		if !initialized {
			if !fgsAfterSet {
				fgsAfter = result.FGS.Revision
			}
			if !orchestrationAfterSet {
				orchestrationAfter = result.Orchestration.Revision
			}
			initialized = true
		}
		result.FGS.Changed = result.FGS.Enabled && result.FGS.Revision > fgsAfter
		result.Orchestration.Changed = result.Orchestration.Revision > orchestrationAfter
		result.Changed = result.FGS.Changed || result.Orchestration.Changed
		result.WaitedMS = int(time.Since(started) / time.Millisecond)
		if result.Changed || timeoutMS == 0 || !time.Now().Before(deadline) {
			writeJSON(response, http.StatusOK, result)
			return
		}
		delay := 50 * time.Millisecond
		if remaining := time.Until(deadline); remaining < delay {
			delay = remaining
		}
		select {
		case <-request.Context().Done():
			return
		case <-time.After(delay):
		}
	}
}
