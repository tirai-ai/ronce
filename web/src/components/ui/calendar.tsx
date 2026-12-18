import type { ComponentProps } from "react";
import { DayPicker } from "react-day-picker";
import { ArrowLeft01Icon, ArrowRight01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { cn } from "@/lib/utils";
import { buttonVariants } from "@/components/ui/button";

export type CalendarProps = ComponentProps<typeof DayPicker>;
type CalendarClassNames = NonNullable<CalendarProps["classNames"]>;

const NAV_BUTTON = cn(
  buttonVariants({ variant: "ghost", size: "icon-sm" }),
  "text-muted-foreground hover:text-foreground",
);

const DAY_BUTTON = [
  "relative flex size-8 items-center justify-center whitespace-nowrap rounded-md p-0 text-xs tabular-nums text-foreground outline-none",
  "transition-[color,background-color,border-radius,box-shadow,scale] duration-150 ease-(--ease-out-strong) hover:not-in-data-selected:bg-foreground/5 active:scale-95",
  "focus-visible:z-10 focus-visible:ring-[3px] focus-visible:ring-ring/25",
  "group-data-selected:bg-primary group-data-selected:text-primary-foreground",
  "group-data-disabled:pointer-events-none group-data-disabled:text-foreground/30 group-data-disabled:line-through",
  "group-data-outside:text-foreground/40 group-data-selected:group-data-outside:text-primary-foreground",
  "group-[.range-start:not(.range-end)]:rounded-e-none group-[.range-end:not(.range-start)]:rounded-s-none",
  "group-[.range-middle]:rounded-none group-[.range-middle]:group-data-selected:bg-primary/10 group-[.range-middle]:group-data-selected:text-foreground",
].join(" ");

const TODAY = [
  "*:after:pointer-events-none *:after:absolute *:after:bottom-0.5 *:after:start-1/2 *:after:z-10 *:after:size-[3px] *:after:-translate-x-1/2 *:after:rounded-full *:after:bg-primary *:after:transition-colors",
  "[&[data-selected]:not(.range-middle)>*]:after:bg-primary-foreground",
].join(" ");

const DEFAULT_CLASS_NAMES: Record<string, string> = {
  months: "relative flex flex-col gap-4 sm:flex-row",
  month: "w-full p-3",
  month_caption: "relative z-20 mx-8 mb-1 flex h-8 items-center justify-center",
  caption_label: "text-xs font-medium",
  nav: "absolute top-3 z-10 flex w-full justify-between px-3",
  button_previous: NAV_BUTTON,
  button_next: NAV_BUTTON,
  weekday: "size-8 p-0 text-[11px] font-medium text-muted-foreground",
  day_button: DAY_BUTTON,
  day: "group size-8 px-0 py-px text-xs",
  range_start: "range-start",
  range_end: "range-end",
  range_middle: "range-middle",
  today: TODAY,
  outside:
    "text-muted-foreground data-selected:bg-primary/10 data-selected:text-muted-foreground",
  hidden: "invisible",
  week_number: "size-8 p-0 text-[11px] font-medium text-muted-foreground",
};

function mergeClassNames(overrides: CalendarClassNames | undefined) {
  const merged: Record<string, string> = { ...DEFAULT_CLASS_NAMES };
  if (!overrides) return merged;
  for (const [key, value] of Object.entries(overrides)) {
    if (typeof value === "string") merged[key] = cn(DEFAULT_CLASS_NAMES[key], value);
  }
  return merged;
}

function Calendar({
  className,
  classNames,
  showOutsideDays = true,
  components,
  ...props
}: CalendarProps) {
  return (
    <DayPicker
      showOutsideDays={showOutsideDays}
      className={cn("w-fit", className)}
      classNames={mergeClassNames(classNames)}
      components={{
        Chevron: ({ orientation, className: c }) =>
          orientation === "left" ? (
            <HugeiconsIcon
              icon={ArrowLeft01Icon}
              strokeWidth={2}
              className={cn("size-4", c)}
            />
          ) : (
            <HugeiconsIcon
              icon={ArrowRight01Icon}
              strokeWidth={2}
              className={cn("size-4", c)}
            />
          ),
        ...components,
      }}
      {...props}
    />
  );
}

export { Calendar };
