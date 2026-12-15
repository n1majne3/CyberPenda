export type FindingStatus = "draft" | "open" | "confirmed" | "fixed" | "retested" | "dismissed";
export type FindingSeverity = "critical" | "high" | "medium" | "low" | "info";
export type FindingProofBasis = "" | "executed_live" | "executed_lab" | "static_unexecuted";

export const findingProofBases: { value: FindingProofBasis; label: string }[] = [
  { value: "", label: "not set" },
  { value: "executed_live", label: "executed live" },
  { value: "executed_lab", label: "executed in lab" },
  { value: "static_unexecuted", label: "static, not executed" },
];

export function findingProofBasisLabel(basis?: FindingProofBasis | string): string {
  return findingProofBases.find((item) => item.value === basis)?.label ?? basis ?? "";
}

export function findingProofBasisVariant(basis?: FindingProofBasis | string): "success" | "info" | "warning" | "outline" {
  if (basis === "executed_live") return "success";
  if (basis === "executed_lab") return "info";
  if (basis === "static_unexecuted") return "warning";
  return "outline";
}

export function isConfirmedStatusWithStaticProof(status: FindingStatus, basis: FindingProofBasis): boolean {
  return (status === "confirmed" || status === "fixed" || status === "retested") && basis === "static_unexecuted";
}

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
  proof_basis?: FindingProofBasis;
  counterevidence?: string;
  impact?: string;
  recommendation?: string;
  reproduction_steps?: string;
  references?: string[];
  cvss_version?: string;
  cvss_vector?: string;
  fact_keys?: string[];
  asset_ids?: string[];
}
