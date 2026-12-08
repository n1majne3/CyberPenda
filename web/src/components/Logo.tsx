import { cn } from "@/lib/utils";

export function Logo({
  className,
  bordered = false,
  spin = false,
}: {
  className?: string;
  bordered?: boolean;
  spin?: boolean;
}) {
  const mark = (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 27 27"
      fill="none"
      role="img"
      aria-label="CyberPenda"
      className={cn("shrink-0", spin && "logo-entrance-spin", className)}
    >
      <path
        d="M3 2.5h5v1h1v2h9v-2h1v-1h5v1h1v1h1v4h-1v1h-1v2h1v1h1v6h-1v2h-1v1h-1v1h-2v1h-3v1h-9v-1h-3v-1h-2v-1h-1v-1h-1v-2h-1v-6h1v-1h1v-2h-1v-1h-1v-4h1v-1h1Z"
        fill="hsl(var(--primary))"
      />
      <path
        d="M7 9.5h13v1h2v1h1v1h1v4h-1v1h-1v1h-5v-1h-7v1h-5v-1h-1v-1h-1v-4h1v-1h1v-1h2Z M11 19.5h5v1h-1v1h-3v-1h-1Z"
        fill="#16191E"
      />
      <path
        d="M9 11.5h2v1h-1v1h-1v1h1v1h1v1h-2v-1h-1v-1h-1v-1h1v-1h1Z M14 11.5h1v2h-1v2h-1v1h-1v-2h1v-2h1Z"
        fill="#66B1FF"
      />
      <path
        d="M16 11.5h2v1h1v1h1v1h-1v1h-1v1h-2v-1h1v-1h1v-1h-1v-1h-1Z"
        fill="#E8F3FF"
      />
    </svg>
  );

  if (!bordered) return mark;

  return (
    <span className="inline-flex items-center justify-center rounded-md border border-border p-1.5">
      {mark}
    </span>
  );
}
