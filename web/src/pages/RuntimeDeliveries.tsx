import { ArrowUp, CircleAlert, ListOrdered, Loader2, X } from "lucide-react";
import type { QueueAction, SteeringDelivery } from "@/lib/api";

function deliveryStatus(delivery: SteeringDelivery) {
  switch (delivery.state) {
    case "pending": return delivery.mode === "send_turn" ? "Queued" : "Steer pending";
    case "dispatch_started": return "Sending…";
    case "applied": return delivery.mode === "in_turn_steer" ? "Steer accepted" : "Turn started";
    case "failed": return delivery.error_code === "operator_canceled" ? "Canceled" : delivery.error || "Delivery failed";
    case "action_required": return delivery.error_code === "delivery_ambiguous"
      ? "Delivery unknown. Check the conversation before sending again."
      : delivery.error || "Check delivery";
  }
}

type Props = {
  deliveries: SteeringDelivery[];
  disabled: boolean;
  onControl: (delivery: SteeringDelivery, action: QueueAction) => void;
};

export function RuntimeDeliveries({ deliveries, disabled, onControl }: Props) {
  const outstanding = deliveries.filter((d) => d.state === "pending" || d.state === "dispatch_started");
  const recent = deliveries.filter((d) => d.state !== "pending" && d.state !== "dispatch_started").reverse();
  const issue = recent.find((d) => d.state === "action_required" || (d.state === "failed" && d.error_code !== "operator_canceled"));
  const summary = issue ?? recent[0];
  return (
    <section aria-label="Message delivery" className="max-h-[26vh] overflow-y-auto rounded-lg border bg-card text-xs">
      {outstanding.map((delivery) => {
        const queued = delivery.state === "pending" && delivery.mode === "send_turn";
        const promote = delivery.promote_mode;
        const action = promote === "in_turn_steer" ? "Steer with" : "Interrupt and send";
        const selection = [delivery.model, delivery.reasoning_effort].filter(Boolean).join(" · ");
        return (
          <div key={delivery.id} className="flex min-w-0 items-center gap-2 border-b px-3 py-1 last:border-0">
            {queued ? <ListOrdered className="size-3.5 shrink-0 text-muted-foreground" /> : <Loader2 className="size-3.5 shrink-0 motion-safe:animate-spin" />}
            <span className="shrink-0 text-muted-foreground">{deliveryStatus(delivery)}</span>
            <span className="min-w-0 flex-1 truncate" title={delivery.text}>{delivery.text}</span>
            {selection && <span className="hidden max-w-32 truncate text-muted-foreground sm:block" title={selection}>{selection}</span>}
            {queued && promote && delivery.target_turn_id && (
              <button type="button" className="inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-1.5 font-medium hover:bg-accent disabled:opacity-50"
                disabled={disabled} onClick={() => onControl(delivery, promote)} aria-label={`${action} ${delivery.text}`}>
                <ArrowUp className="size-3.5" />{promote === "in_turn_steer" ? "Steer" : "Interrupt and send"}
              </button>
            )}
            {queued && (
              <button type="button" className="shrink-0 rounded p-1.5 text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50"
                disabled={disabled} onClick={() => onControl(delivery, "cancel")} aria-label={`Cancel queued message ${delivery.text}`} title="Cancel queued message">
                <X className="size-3.5" />
              </button>
            )}
          </div>
        );
      })}
      {summary && (
        <details>
          <summary className="cursor-pointer px-3 py-1.5 text-muted-foreground">
            {issue && <CircleAlert className="mr-1 inline size-3.5 text-warning-foreground" />}
            <span aria-live="polite">{deliveryStatus(summary)}</span>
          </summary>
          <ol className="divide-y px-3 pb-1">
            {recent.map((delivery) => (
              <li key={delivery.id} className="flex flex-wrap justify-between gap-x-3 gap-y-1 py-1.5">
                <span className="min-w-0 truncate" title={delivery.text}>{delivery.text}</span>
                <span className="text-muted-foreground">{delivery.error_code === "delivery_ambiguous" ? "Unconfirmed" : deliveryStatus(delivery)}</span>
              </li>
            ))}
          </ol>
        </details>
      )}
    </section>
  );
}
