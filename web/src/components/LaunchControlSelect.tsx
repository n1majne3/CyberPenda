import { ChevronsUpDown, type LucideIcon } from "lucide-react";
import { Select, type SelectProps } from "@/components/ui";
import { cn } from "@/lib/utils";

export function ControlSelect({ leadingIcon: LeadingIcon, className, children, ...props }: SelectProps & { leadingIcon?: LucideIcon }) {
  return (
    <div className="relative mt-1.5">
      {LeadingIcon && <LeadingIcon className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />}
      <Select
        {...props}
        className={cn("h-[34px] appearance-none rounded-lg bg-card px-2.5 pr-8 text-[13px] shadow-none", LeadingIcon && "pl-8", className)}
      >
        {children}
      </Select>
      <ChevronsUpDown className="pointer-events-none absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
    </div>
  );
}
