package fgs_test

import (
	"strings"
	"testing"

	"pentest/internal/fgs"
)

func TestReportShowsAcceptedCriteriaAndResultsWithoutLegacyRecords(t *testing.T) {
	s, c := fixture(t)
	submit(t, s, c, 1, fgs.Operation{Op: "goal.create", Key: "goal:a", Title: "Check access", SuccessCriteria: "Access result known"}, fgs.Operation{Op: "step.create", Key: "step:a", Goal: "goal:a", Action: "Check endpoint"}, fgs.Operation{Op: "fact.append", Key: "fact:a", Step: "step:a", Summary: "Access denied", Body: "HTTP 403"}, fgs.Operation{Op: "step.transition", Key: "step:a", From: "open", To: "done", Outputs: []string{"fact:a"}})
	report, err := s.Report(t.Context(), c, "Access review")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Access review", "Access result known", "Check endpoint", "Access denied", "HTTP 403", "open"} {
		if !strings.Contains(report.Markdown, text) {
			t.Fatalf("missing %q in report", text)
		}
	}
	if report.Revision != 1 || strings.Contains(report.Markdown, "Finding") {
		t.Fatalf("report invented legacy semantics: %+v", report)
	}
}

func TestReportShowsStepHandoffAndFactProvenance(t *testing.T) {
	s, c := fixture(t)
	submit(t, s, c, 1,
		fgs.Operation{Op: "goal.create", Key: "goal:auth", Title: "Check auth bypass", SuccessCriteria: "Bypass verified or ruled out"},
		fgs.Operation{
			Op:       "step.create",
			Key:      "step:probe",
			Goal:     "goal:auth",
			Action:   "Probe admin API",
			Executor: "worker-api",
			Handoff: &fgs.Handoff{
				Target:         "https://acme.test/api/admin",
				Scope:          "GET/POST with unauthenticated and low-priv sessions",
				DoNotRepeat:    []string{"port scan", "TLS check"},
				ExpectedOutput: "HTTP status and response body for each actor",
			},
		},
		fgs.Operation{
			Op:      "fact.append",
			Key:     "fact:denied",
			Step:    "step:probe",
			Summary: "Unauthenticated GET /api/admin returned 403",
			Body:    "Received 403 Forbidden from gateway.",
			Source:  fgs.SourceToolOutput,
			Outcome: "negative",
			ObservationScope: &fgs.ObservationScope{
				Target:   "https://acme.test",
				Path:     "/api/admin",
				Method:   "GET",
				Actor:    "anonymous",
				Status:   "403",
				Untested: []string{"POST method", "low-priv user token"},
			},
		},
		fgs.Operation{Op: "step.transition", Key: "step:probe", From: "open", To: "done", Outputs: []string{"fact:denied"}},
	)
	report, err := s.Report(t.Context(), c, "Auth review")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Executor: worker-api",
		"Handoff target: https://acme.test/api/admin",
		"Handoff scope: GET/POST with unauthenticated and low-priv sessions",
		"Expected output: HTTP status and response body for each actor",
		"Do not repeat: port scan, TLS check",
		"Source: tool_output",
		"Outcome: negative",
		"Observation scope:",
		"target=https://acme.test",
		"path=/api/admin",
		"method=GET",
		"actor=anonymous",
		"status=403",
		"Untested: POST method, low-priv user token",
	} {
		if !strings.Contains(report.Markdown, want) {
			t.Fatalf("missing %q in report:\n%s", want, report.Markdown)
		}
	}
}
