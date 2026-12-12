export interface ReportSectionInput {
  id: string;
  title: string;
  markdown: string;
}

export interface ReportDocumentInput {
  title: string;
  sections: ReportSectionInput[];
}

export interface ReportSnapshot {
  id: string;
  project_id: string;
  revision: number;
  document_sha256: string;
  status: "html_rendered" | "pdf_rendered" | "pdf_unavailable" | "pdf_failed";
  renderer?: string;
  error?: string;
  created_at: string;
}
