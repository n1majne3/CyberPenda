export const assetTypeLabels: Record<string, string> = {
  root_domain: "Root domain",
  subdomain: "Subdomain",
  ip: "IP",
  service: "Service",
  endpoint: "Endpoint",
};

export const assetScopeLabels: Record<string, string> = {
  in_scope: "In scope",
  out_of_scope: "Out of scope",
  excluded: "Excluded",
};

export function assetScopeVariant(status: string): "success" | "warning" | "destructive" {
  if (status === "in_scope") return "success";
  if (status === "excluded") return "destructive";
  return "warning";
}
