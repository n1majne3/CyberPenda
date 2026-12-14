package finding

import (
	"errors"
	"time"
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusOpen      Status = "open"
	StatusConfirmed Status = "confirmed"
	StatusFixed     Status = "fixed"
	StatusRetested  Status = "retested"
	StatusDismissed Status = "dismissed"
)

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

type ProofBasis string

const (
	ProofBasisExecutedLive     ProofBasis = "executed_live"
	ProofBasisExecutedLab      ProofBasis = "executed_lab"
	ProofBasisStaticUnexecuted ProofBasis = "static_unexecuted"
)

var (
	ErrInvalidInput       = errors.New("invalid Finding input")
	ErrNotFound           = errors.New("Finding not found")
	ErrTrustedOrigin      = errors.New("Finding Trusted Origin is not proven")
	ErrFactNotFound       = errors.New("FGS Fact anchor not found")
	ErrAssetNotFound      = errors.New("Project Asset not found")
	ErrImmutableEvidence  = errors.New("Finding evidence is immutable")
	ErrInvalidProjectKind = errors.New("Findings require a Pentest Project")
)

type OriginKind string

const (
	OriginOperator OriginKind = "operator"
	OriginRuntime  OriginKind = "runtime"
)

type Origin struct {
	Kind           OriginKind
	ActorID        string
	TaskID         string
	ContinuationID string
}

type SourceSnapshot struct {
	Title             string
	Severity          Severity
	Category          string
	Summary           string
	Description       string
	Proof             string
	Impact            string
	Recommendation    string
	ReproductionSteps string
	References        []string
	CVSSVersion       string
	CVSSVector        string
}

type Input struct {
	Title             string          `json:"title"`
	SourceKey         string          `json:"source_key,omitempty"`
	Status            Status          `json:"status,omitempty"`
	Severity          Severity        `json:"severity"`
	Category          string          `json:"category,omitempty"`
	Summary           string          `json:"summary,omitempty"`
	Description       string          `json:"description,omitempty"`
	Proof             string          `json:"proof,omitempty"`
	ProofBasis        ProofBasis      `json:"proof_basis,omitempty"`
	Counterevidence   string          `json:"counterevidence,omitempty"`
	Impact            string          `json:"impact,omitempty"`
	Recommendation    string          `json:"recommendation,omitempty"`
	ReproductionSteps string          `json:"reproduction_steps,omitempty"`
	References        []string        `json:"references,omitempty"`
	CVSSVersion       string          `json:"cvss_version,omitempty"`
	CVSSVector        string          `json:"cvss_vector,omitempty"`
	FactKeys          []string        `json:"fact_keys,omitempty"`
	AssetIDs          []string        `json:"asset_ids,omitempty"`
	Evidence          []EvidenceInput `json:"evidence,omitempty"`
	SourceSnapshot    SourceSnapshot  `json:"-"`
}

type Patch struct {
	Title             *string          `json:"title,omitempty"`
	Status            *Status          `json:"status,omitempty"`
	Severity          *Severity        `json:"severity,omitempty"`
	Category          *string          `json:"category,omitempty"`
	Summary           *string          `json:"summary,omitempty"`
	Description       *string          `json:"description,omitempty"`
	Proof             *string          `json:"proof,omitempty"`
	ProofBasis        *ProofBasis      `json:"proof_basis,omitempty"`
	Counterevidence   *string          `json:"counterevidence,omitempty"`
	Impact            *string          `json:"impact,omitempty"`
	Recommendation    *string          `json:"recommendation,omitempty"`
	ReproductionSteps *string          `json:"reproduction_steps,omitempty"`
	References        *[]string        `json:"references,omitempty"`
	CVSSVersion       *string          `json:"cvss_version,omitempty"`
	CVSSVector        *string          `json:"cvss_vector,omitempty"`
	FactKeys          *[]string        `json:"fact_keys,omitempty"`
	AssetIDs          *[]string        `json:"asset_ids,omitempty"`
	Evidence          *[]EvidenceInput `json:"evidence,omitempty"`
	SourceSnapshot    *SourceSnapshot  `json:"-"`
}

type FactAnchor struct {
	ProjectID string    `json:"project_id"`
	FindingID string    `json:"finding_id"`
	FactKey   string    `json:"fact_key"`
	Version   int       `json:"fact_version"`
	Summary   string    `json:"fact_summary"`
	Body      string    `json:"fact_body,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type AssetLink struct {
	ProjectID  string    `json:"project_id"`
	FindingID  string    `json:"finding_id"`
	AssetID    string    `json:"asset_id"`
	AssetType  string    `json:"asset_type"`
	AssetValue string    `json:"asset_value"`
	CreatedAt  time.Time `json:"created_at"`
}

type EvidenceInput struct {
	ID           string `json:"id,omitempty"`
	ArtifactType string `json:"artifact_type"`
	Summary      string `json:"summary"`
	MediaType    string `json:"media_type,omitempty"`
	ArtifactRef  string `json:"artifact_ref,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Size         int64  `json:"size,omitempty"`
	CapturedAt   string `json:"captured_at,omitempty"`
	Snapshot     string `json:"snapshot,omitempty"`
}

type Evidence struct {
	ProjectID    string    `json:"project_id"`
	FindingID    string    `json:"finding_id"`
	ID           string    `json:"id"`
	ArtifactType string    `json:"artifact_type"`
	Summary      string    `json:"summary"`
	MediaType    string    `json:"media_type,omitempty"`
	ArtifactRef  string    `json:"artifact_ref,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	Size         int64     `json:"size,omitempty"`
	CapturedAt   string    `json:"captured_at,omitempty"`
	Snapshot     string    `json:"snapshot,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type Finding struct {
	ID                    string         `json:"id"`
	ProjectID             string         `json:"project_id"`
	Title                 string         `json:"title"`
	SourceKey             string         `json:"source_key,omitempty"`
	Status                Status         `json:"status"`
	Severity              Severity       `json:"severity"`
	Category              string         `json:"category,omitempty"`
	Summary               string         `json:"summary,omitempty"`
	Description           string         `json:"description,omitempty"`
	Proof                 string         `json:"proof,omitempty"`
	ProofBasis            ProofBasis     `json:"proof_basis,omitempty"`
	Counterevidence       string         `json:"counterevidence,omitempty"`
	Impact                string         `json:"impact,omitempty"`
	Recommendation        string         `json:"recommendation,omitempty"`
	ReproductionSteps     string         `json:"reproduction_steps,omitempty"`
	References            []string       `json:"references,omitempty"`
	CVSSVersion           string         `json:"cvss_version,omitempty"`
	CVSSVector            string         `json:"cvss_vector,omitempty"`
	FactAnchors           []FactAnchor   `json:"fact_anchors"`
	Assets                []AssetLink    `json:"assets"`
	Evidence              []Evidence     `json:"evidence"`
	SourceSnapshot        SourceSnapshot `json:"-"`
	CreatedByKind         OriginKind     `json:"created_by_kind"`
	CreatedByActorID      string         `json:"created_by_actor_id,omitempty"`
	CreatedTaskID         string         `json:"created_task_id,omitempty"`
	CreatedContinuationID string         `json:"created_continuation_id,omitempty"`
	UpdatedByKind         OriginKind     `json:"updated_by_kind"`
	UpdatedByActorID      string         `json:"updated_by_actor_id,omitempty"`
	UpdatedTaskID         string         `json:"updated_task_id,omitempty"`
	UpdatedContinuationID string         `json:"updated_continuation_id,omitempty"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
}

func validStatus(status Status) bool {
	switch status {
	case StatusDraft, StatusOpen, StatusConfirmed, StatusFixed, StatusRetested, StatusDismissed:
		return true
	default:
		return false
	}
}

func validProofBasis(basis ProofBasis) bool {
	switch basis {
	case "", ProofBasisExecutedLive, ProofBasisExecutedLab, ProofBasisStaticUnexecuted:
		return true
	default:
		return false
	}
}

func validSeverity(severity Severity) bool {
	switch severity {
	case SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo:
		return true
	default:
		return false
	}
}
