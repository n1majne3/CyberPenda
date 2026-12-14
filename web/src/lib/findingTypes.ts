export type FindingStatus = "draft" | "open" | "confirmed" | "fixed" | "retested" | "dismissed";
export type FindingSeverity = "critical" | "high" | "medium" | "low" | "info";
export type FindingProofBasis = "" | "executed_live" | "executed_lab" | "static_unexecuted";

export interface FindingFactAnchor {
  project_id: string;
  finding_id: string;
  fact_key: string;
  fact_version: number;
  fact_summary: string;
  fact_body?: string;
  created_at: string;
}

export interface FindingAssetLink {
  project_id: string;
  finding_id: string;
  asset_id: string;
  asset_type: string;
  asset_value: string;
  created_at: string;
}

export interface FindingEvidence {
  project_id: string;
  finding_id: string;
  id: string;
  artifact_type: string;
  summary: string;
  media_type?: string;
  artifact_ref?: string;
  sha256?: string;
  size?: number;
  captured_at?: string;
  snapshot?: string;
  created_at: string;
}

export interface Finding {
  id: string;
  project_id: string;
  title: string;
  source_key?: string;
  status: FindingStatus;
  severity: FindingSeverity;
  category?: string;
  summary?: string;
  description?: string;
  proof?: string;
  proof_basis?: FindingProofBasis;
  counterevidence?: string;
  impact?: string;
  recommendation?: string;
  reproduction_steps?: string;
  references?: string[];
  cvss_version?: string;
  cvss_vector?: string;
  fact_anchors: FindingFactAnchor[];
  assets: FindingAssetLink[];
  evidence: FindingEvidence[];
  created_at: string;
  updated_at: string;
}

export interface FindingInput {
  title: string;
  source_key?: string;
  status?: FindingStatus;
  severity: FindingSeverity;
  category?: string;
  summary?: string;
  description?: string;
  proof?: string;
  impact?: string;
  recommendation?: string;
  reproduction_steps?: string;
  references?: string[];
  cvss_version?: string;
  cvss_vector?: string;
  fact_keys?: string[];
  asset_ids?: string[];
}
