export interface TrafficExchange {
  id: string;
  project_id: string;
  owner_kind: "operator" | "task" | "session";
  task_id: string;
  session_id: string;
  continuation_id: string;
  actor_id: string;
  method: string;
  url: string;
  scheme: string;
  host: string;
  port: number;
  path: string;
  query: string;
  request_headers: Record<string, string[]>;
  request_body: string;
  request_body_truncated: boolean;
  request_body_bytes: number;
  response_status: number;
  response_headers: Record<string, string[]>;
  response_body: string;
  response_body_truncated: boolean;
  response_body_bytes: number;
  started_at: string;
  duration_ms: number;
  asset_id: string;
  error: string;
  masked_fields: string[];
  masker: string;
  created_at: string;
}

export interface TrafficPolicy {
  owner_kind: "project" | "session";
  owner_id: string;
  enabled: boolean;
  defaulted: boolean;
  updated_by_kind: string;
  updated_by_actor_id: string;
  updated_at: string;
}

export interface TrafficExchangeList {
  exchanges: TrafficExchange[];
}
