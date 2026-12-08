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
        d="M3 1.5h5v1h1v1h1v1h7v-1h1v-1h1v-1h5v1h1v1h1v1h1v4h-1v1h-1v2h1v1h1v6h-1v2h-1v1h-1v1h-1v1h-2v1h-3v1h-9v-1h-3v-1h-2v-1h-1v-1h-1v-1h-1v-2h-1v-6h1v-1h1v-2h-1v-1h-1v-4h1v-1h1v-1h1Z"
        fill="#16191E"
      />
      <path
        d="M3 2.5h5v1h1v2h9v-2h1v-1h5v1h1v1h1v4h-1v1h-1v2h1v1h1v6h-1v2h-1v1h-1v1h-2v1h-3v1h-9v-1h-3v-1h-2v-1h-1v-1h-1v-2h-1v-6h1v-1h1v-2h-1v-1h-1v-4h1v-1h1Z"
        fill="#FFFFFF"
      />
      <path
        d="M7 9.5h13v1h2v1h1v1h1v4h-1v1h-1v1h-5v-1h-7v1h-5v-1h-1v-1h-1v-4h1v-1h1v-1h2Z M11 19.5h5v1h-1v1h-3v-1h-1Z"
        fill="#16191E"
      />
      <path
        d="M9 11.5h2v1h-1v1h-1v1h1v1h1v1h-2v-1h-1v-1h-1v-1h1v-1h1Z M14 11.5h1v2h-1v2h-1v1h-1v-2h1v-2h1Z"
        fill="hsl(var(--primary))"
      />
      <path
        d="M16 11.5h2v1h1v1h1v1h-1v1h-1v1h-2v-1h1v-1h1v-1h-1v-1h-1Z"
        fill="#8A38F2"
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

export function LogoWordmark({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 70 11"
      fill="none"
      aria-hidden="true"
      className={cn("shrink-0", className)}
    >
      <path
        d="M1 0h6v1h1v2h-2v-1h-4v4h4v-1h2v2h-1v1h-6v-1h-1v-6h1ZM16 0h2v2h3v1h1v4h-1v1h-5ZM35 0h6v1h1v4h-1v1h-4v2h-2ZM61 0h2v8h-5v-1h-1v-4h1v-1h3ZM37 2v2h3v-2ZM9 2h2v4h2v-4h2v4h-1v1h-1v3h-1v1h-3v-2h2v-2h-1v-1h-1ZM24 2h4v1h1v2h-4v2h4v1h-5v-1h-1v-4h1ZM25 3v1h2v-1ZM30 2h4v2h-2v4h-2ZM44 2h4v1h1v2h-4v2h4v1h-5v-1h-1v-4h1ZM45 3v1h2v-1ZM50 2h5v1h1v5h-2v-4h-2v4h-2ZM65 2h4v1h1v5h-5v-1h-1v-2h1v-1h3v-1h-3ZM18 4v3h2v-3ZM59 4v3h2v-3ZM66 5v2h2v-2Z"
        fill="currentColor"
      />
    </svg>
  );
}
