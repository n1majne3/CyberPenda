package report

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"pentest/internal/finding"
	"pentest/internal/project"
)

const DocumentSchema = "project-report-document/v1"
const DefaultTemplate = "default/v1"

var ErrInvalidDocumentInput = errors.New("invalid Report Document input")

type SectionInput struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

type Input struct {
	Title    string         `json:"title"`
	Sections []SectionInput `json:"sections"`
}

type Section struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

type DocumentProject struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Document struct {
	Schema   string               `json:"schema"`
	Template string               `json:"template"`
	Title    string               `json:"title"`
	Project  DocumentProject      `json:"project"`
	Scope    project.Scope        `json:"scope"`
	Sections []Section            `json:"sections"`
	Counts   finding.ReportCounts `json:"counts"`
	Findings []finding.Finding    `json:"findings"`
}

var sectionIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,79}$`)

func DefaultInput(found project.Project) Input {
	return Input{
		Title: strings.TrimSpace(found.Name + " Pentest Report"),
		Sections: []SectionInput{
			{ID: "executive_summary", Title: "Executive Summary"},
			{ID: "methodology", Title: "Methodology"},
			{ID: "appendix", Title: "Appendix"},
		},
	}
}

func NormalizeInput(input Input) Input {
	input.Title = strings.TrimSpace(input.Title)
	for index := range input.Sections {
		input.Sections[index].ID = strings.TrimSpace(input.Sections[index].ID)
		input.Sections[index].Title = strings.TrimSpace(input.Sections[index].Title)
	}
	return input
}

func ValidateInput(input Input) error {
	if input.Title == "" || len(input.Title) > 240 || !utf8.ValidString(input.Title) || strings.ContainsAny(input.Title, "\r\n") {
		return ErrInvalidDocumentInput
	}
	if len(input.Sections) == 0 || len(input.Sections) > 20 {
		return ErrInvalidDocumentInput
	}
	seen := map[string]bool{}
	for _, section := range input.Sections {
		if !sectionIDPattern.MatchString(section.ID) || seen[section.ID] {
			return ErrInvalidDocumentInput
		}
		seen[section.ID] = true
		if section.Title == "" || len(section.Title) > 240 || strings.ContainsAny(section.Title, "\r\n") {
			return ErrInvalidDocumentInput
		}
		if len(section.Markdown) > 64<<10 || !utf8.ValidString(section.Markdown) {
			return ErrInvalidDocumentInput
		}
	}
	return nil
}

func BuildDocument(found project.Project, items []finding.Finding, input Input) Document {
	reportData := finding.BuildReport(found, items)
	sections := make([]Section, 0, len(input.Sections))
	for _, section := range input.Sections {
		sections = append(sections, Section{ID: section.ID, Title: section.Title, Markdown: section.Markdown})
	}
	return Document{
		Schema:   DocumentSchema,
		Template: DefaultTemplate,
		Title:    input.Title,
		Project:  DocumentProject{ID: found.ID, Name: found.Name, Description: found.Description},
		Scope:    found.Scope,
		Sections: sections,
		Counts:   reportData.Counts,
		Findings: reportData.Findings,
	}
}

func CanonicalDocumentJSON(document Document) ([]byte, error) {
	return json.Marshal(document)
}

func DocumentHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
