package finding

import (
	"encoding/json"
	"sort"

	"pentest/internal/project"
)

const ReportSchema = "project-findings-report/v1"

type CountEntry struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type ReportCounts struct {
	Total      int          `json:"total"`
	ByStatus   []CountEntry `json:"by_status"`
	BySeverity []CountEntry `json:"by_severity"`
}

type ReportProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Report struct {
	Schema   string        `json:"schema"`
	Project  ReportProject `json:"project"`
	Counts   ReportCounts  `json:"counts"`
	Findings []Finding     `json:"findings"`
}

var severityRank = map[Severity]int{
	SeverityCritical: 0,
	SeverityHigh:     1,
	SeverityMedium:   2,
	SeverityLow:      3,
	SeverityInfo:     4,
}

var statusRank = map[Status]int{
	StatusConfirmed: 0,
	StatusOpen:      1,
	StatusDraft:     2,
	StatusFixed:     3,
	StatusRetested:  4,
	StatusDismissed: 5,
}

func SortFindings(items []Finding) {
	sort.SliceStable(items, func(i, j int) bool {
		if statusRank[items[i].Status] != statusRank[items[j].Status] {
			return statusRank[items[i].Status] < statusRank[items[j].Status]
		}
		if severityRank[items[i].Severity] != severityRank[items[j].Severity] {
			return severityRank[items[i].Severity] < severityRank[items[j].Severity]
		}
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].ID < items[j].ID
	})
}

func countBy[T ~string](values []T, order []T) []CountEntry {
	counts := map[T]int{}
	for _, value := range values {
		counts[value]++
	}
	entries := make([]CountEntry, 0, len(counts))
	seen := map[T]bool{}
	for _, value := range order {
		if counts[value] > 0 {
			entries = append(entries, CountEntry{Value: string(value), Count: counts[value]})
			seen[value] = true
		}
	}
	rest := make([]string, 0)
	for value := range counts {
		if !seen[value] {
			rest = append(rest, string(value))
		}
	}
	sort.Strings(rest)
	for _, value := range rest {
		entries = append(entries, CountEntry{Value: value, Count: counts[T(value)]})
	}
	return entries
}

func BuildReport(found project.Project, items []Finding) Report {
	ordered := append([]Finding(nil), items...)
	SortFindings(ordered)
	statuses := make([]Status, 0, len(ordered))
	severities := make([]Severity, 0, len(ordered))
	for _, item := range ordered {
		statuses = append(statuses, item.Status)
		severities = append(severities, item.Severity)
	}
	return Report{
		Schema:  ReportSchema,
		Project: ReportProject{ID: found.ID, Name: found.Name},
		Counts: ReportCounts{
			Total:      len(ordered),
			ByStatus:   countBy(statuses, []Status{StatusConfirmed, StatusOpen, StatusDraft, StatusFixed, StatusRetested, StatusDismissed}),
			BySeverity: countBy(severities, []Severity{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo}),
		},
		Findings: ordered,
	}
}

func RenderReportJSON(report Report) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}
