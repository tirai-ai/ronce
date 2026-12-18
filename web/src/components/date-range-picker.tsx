import { useState } from "react";
import { Calendar03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import type { DateRange } from "react-day-picker";
import { Calendar } from "@/components/ui/calendar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

// Date range picker — same footprint as a sm Select. Values are YYYY-MM-DD
// strings so they can live in URL search params.
export function DateRangePicker({
  from,
  to,
  onChange,
  placeholder = "Any time",
  className,
}: {
  from?: string;
  to?: string;
  onChange: (from: string | undefined, to: string | undefined) => void;
  placeholder?: string;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const range: DateRange | undefined =
    from || to
      ? { from: from ? parseDay(from) : undefined, to: to ? parseDay(to) : undefined }
      : undefined;

  const label = from || to ? `${from ? short(from) : "…"} – ${to ? short(to) : "…"}` : placeholder;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className={cn(
          "flex h-8 w-fit items-center justify-between gap-2 rounded-md border border-input bg-transparent px-3 text-xs whitespace-nowrap shadow-xs transition-[color,box-shadow] outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30 dark:hover:bg-input/50",
          !from && !to && "text-muted-foreground",
          className,
        )}
      >
        <HugeiconsIcon
          icon={Calendar03Icon}
          strokeWidth={2}
          className="size-3.5 shrink-0 opacity-60"
        />
        <span className="line-clamp-1">{label}</span>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-auto p-0">
        <Calendar
          mode="range"
          defaultMonth={range?.from}
          selected={range}
          onSelect={(r) => {
            onChange(r?.from ? toDay(r.from) : undefined, r?.to ? toDay(r.to) : undefined);
            if (r?.from && r?.to) setOpen(false);
          }}
          numberOfMonths={2}
        />
      </PopoverContent>
    </Popover>
  );
}

function parseDay(s: string): Date {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y, m - 1, d);
}

const pad = (n: number) => String(n).padStart(2, "0");

function toDay(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function short(s: string): string {
  return parseDay(s).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}
