export type OrchestrationMessage={id:string;project_id:string;task_id?:string;session_id?:string;type:string;subject:string;body:string;sender_kind:string;sender_actor_id:string;recipient_kind:string;recipient_task_id?:string;recipient_session_id?:string;status:string;in_reply_to?:string;created_at:string;read_at?:string;answered_at?:string};
export type OrchestrationGate={id:string;project_id:string;task_id?:string;session_id?:string;asset_id:string;action:string;reason:string;status:string;requested_by_kind:string;decision_note?:string;created_at:string;updated_at:string;decided_at?:string;asset_value?:string;asset_type?:string;scope_status?:string};
export type OrchestrationAttentionItem={id:string;project_id:string;kind:"gate_decision"|"message_reply";source_id:string;title:string;summary:string;status:string;created_at:string;updated_at:string;resolved_at?:string;resolution?:string;gate?:OrchestrationGate;message?:OrchestrationMessage};
export type OrchestrationMessageList={messages:OrchestrationMessage[]};
export type OrchestrationGateList={gates:OrchestrationGate[]};
export type OrchestrationAttentionList={items:OrchestrationAttentionItem[]};
