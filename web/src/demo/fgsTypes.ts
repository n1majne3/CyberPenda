
import type { FGSNode } from "@/lib/fgsTypes";

export type { FGSNode };

export type FGSEdge = { from: string; to: string; relation: string };

export type FGSGraph = {
  revision: number;
  next_cursor?: string;
  nodes: FGSNode[];
  edges: FGSEdge[];
};

export type FGSStatus = {
  action_required: number;
  last_accepted_at?: string;
  receipts: { id: string; continuation_id: string; state: string; revision?: number; message?: string }[];
};

export type FGSReport = { revision: number; markdown: string };
