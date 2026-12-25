import { BarChart } from "@risinghq/ui/solid/chart";

import type { Days } from "./api.ts";
import { dayName } from "./words.ts";
import "./DayBars.css";

/** A bar for each day. */
export function DayBars(props: { label: string; days: Days }) {
  return (
    <BarChart
      class="day-bars"
      label={`${props.label} by day`}
      labels={props.days.bars.map((bar) => dayName(bar.day))}
      series={[
        {
          name: props.label,
          values: props.days.bars.map((bar) => bar.amount),
        },
      ]}
      unit={props.days.unit}
      decimals={props.days.decimals}
    />
  );
}
