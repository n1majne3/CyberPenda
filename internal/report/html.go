package report

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"os"
	"strings"
	"time"

	"pentest/internal/finding"
	"pentest/internal/project"
)

type htmlSection struct {
	ID       string
	Anchor   string
	Title    string
	HTML     template.HTML
	Appendix bool
}

type htmlEvidence struct {
	finding.Evidence
	ImageData template.URL
}

type htmlFinding struct {
	finding.Finding
	Evidence           []htmlEvidence
	DescriptionHTML    template.HTML
	ProofHTML          template.HTML
	ReproductionHTML   template.HTML
	ImpactHTML         template.HTML
	RecommendationHTML template.HTML
}

type htmlView struct {
	Title       string
	GeneratedAt string
	Project     DocumentProject
	Scope       project.Scope
	Counts      finding.ReportCounts
	Sections    []htmlSection
	Appendices  []htmlSection
	Findings    []htmlFinding
	ScopeRows   []htmlLabelValue
}

type htmlLabelValue struct {
	Label string
	Value string
}

func RenderDocumentHTML(document Document, generatedAt time.Time) (string, error) {
	return RenderDocumentHTMLWithArtifactRoot(document, generatedAt, "")
}

func RenderDocumentHTMLWithArtifactRoot(document Document, generatedAt time.Time, artifactRoot string) (string, error) {
	view, err := documentHTMLView(document, generatedAt, artifactRoot)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := reportHTMLTemplate.Execute(&output, view); err != nil {
		return "", err
	}
	return output.String(), nil
}

func documentHTMLView(document Document, generatedAt time.Time, artifactRoot string) (htmlView, error) {
	view := htmlView{
		Title:       document.Title,
		GeneratedAt: generatedAt.UTC().Format(time.RFC3339),
		Project:     document.Project,
		Scope:       document.Scope,
		Counts:      document.Counts,
		ScopeRows:   scopeRows(document.Scope),
	}
	for _, section := range document.Sections {
		fragment, err := markdownFragment(section.Markdown)
		if err != nil {
			return htmlView{}, err
		}
		item := htmlSection{ID: section.ID, Anchor: "section-" + section.ID, Title: section.Title, HTML: fragment, Appendix: section.ID == "appendix"}
		if item.Appendix {
			view.Appendices = append(view.Appendices, item)
		} else {
			view.Sections = append(view.Sections, item)
		}
	}
	for _, item := range document.Findings {
		rendered := htmlFinding{Finding: item}
		for _, evidence := range item.Evidence {
			renderedEvidence := htmlEvidence{Evidence: evidence}
			if artifactRoot != "" {
				renderedEvidence.ImageData = findingImageDataURI(artifactRoot, document.Project.ID, item.ID, evidence.ArtifactRef, evidence.MediaType, evidence.SHA256)
			}
			rendered.Evidence = append(rendered.Evidence, renderedEvidence)
		}
		var err error
		if rendered.DescriptionHTML, err = markdownFragment(item.Description); err != nil {
			return htmlView{}, err
		}
		if rendered.ProofHTML, err = markdownFragment(item.Proof); err != nil {
			return htmlView{}, err
		}
		if rendered.ReproductionHTML, err = markdownFragment(item.ReproductionSteps); err != nil {
			return htmlView{}, err
		}
		if rendered.ImpactHTML, err = markdownFragment(item.Impact); err != nil {
			return htmlView{}, err
		}
		if rendered.RecommendationHTML, err = markdownFragment(item.Recommendation); err != nil {
			return htmlView{}, err
		}
		view.Findings = append(view.Findings, rendered)
	}
	return view, nil
}

func scopeRows(scope project.Scope) []htmlLabelValue {
	rows := []htmlLabelValue{}
	add := func(label string, values []string) {
		if len(values) != 0 {
			rows = append(rows, htmlLabelValue{Label: label, Value: strings.Join(values, ", ")})
		}
	}
	add("Domains", scope.Domains)
	add("IPs", scope.IPs)
	add("CIDRs", scope.CIDRs)
	add("URLs", scope.URLs)
	add("Ports", scope.Ports)
	add("Excluded", scope.Excluded)
	add("Testing limits", scope.TestingLimits)
	add("Capabilities", scope.Capabilities)
	if strings.TrimSpace(scope.Notes) != "" {
		rows = append(rows, htmlLabelValue{Label: "Notes", Value: scope.Notes})
	}
	return rows
}

func findingImageDataURI(artifactRoot, projectID, findingID, artifactRef, mediaType, sha256Hex string) template.URL {
	if mediaType != "image/png" && mediaType != "image/jpeg" && mediaType != "image/gif" {
		return ""
	}
	artifactPath, err := finding.ManagedFindingArtifactPath(artifactRoot, projectID, findingID, artifactRef)
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(artifactPath)
	if err != nil {
		return ""
	}
	validatedMediaType, _, validImage := finding.ManagedImageType(raw)
	if !validImage || validatedMediaType != mediaType {
		return ""
	}
	sum := sha256.Sum256(raw)
	if sha256Hex == "" || hex.EncodeToString(sum[:]) != sha256Hex {
		return ""
	}
	return template.URL("data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(raw))
}
