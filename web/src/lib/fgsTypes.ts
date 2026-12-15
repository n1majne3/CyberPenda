export type FGSFactSource =
  | "target_response"
  | "tool_output"
  | "operator_input"
  | "third_party_intel"
  | "inference";

export type FGSFactOutcome = "positive" | "negative" | "blocked";

export interface FGSObservationScope {
  target?: string;
  path?: string;
  method?: string;
  actor?: string;
  status?: string;
  untested?: string[];
}

export interface FGSStepHandoff {
  target: string;
  scope: string;
  do_not_repeat?: string[];
  expected_output: string;
}

export interface FGSNode {
  key: string;
  type: "goal" | "step" | "fact";
  version: number;
  state?: string;
  title?: string;
  action?: string;
  summary?: string;
  body?: string;
  reason?: string;
  success_criteria?: string;
  executor?: string;
  parent_goal?: string;
  goal?: string;
  step?: string;
  facts?: string[];
  outputs?: string[];
  inputs?: string[];
  accepted_at?: string;
  source?: FGSFactSource | string;
  outcome?: FGSFactOutcome | string;
  observation_scope?: FGSObservationScope;
  handoff?: FGSStepHandoff;
}

export function factSourceLabel(source?: string): string {
  switch (source) {
    case "target_response":
      return "target response";
    case "tool_output":
      return "tool output";
    case "operator_input":
      return "operator input";
    case "third_party_intel":
      return "third-party intel";
    case "inference":
      return "inference";
    default:
      return source ?? "";
  }
}

export function factOutcomeVariant(outcome?: string): "success" | "warning" | "outline" {
  if (outcome === "positive") return "success";
  if (outcome === "blocked") return "warning";
  return "outline";
}
