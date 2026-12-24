import { For, createMemo, createSignal } from "solid-js";

import type { Day } from "./api.ts";
import { dayName } from "./words.ts";
import "./DayBars.css";

/** A bar for each day, under the amount of the highest or the pointed one. */
export function DayBars(props: { label: string; days: Day[] }) {
  const [pointed, setPointed] = createSignal<Day | null>(null);

  const highest = createMemo(() =>
    props.days.reduce((most, one) => (one.amount > most.amount ? one : most)),
  );
  const height = (day: Day) =>
    highest().amount > 0 ? day.amount / highest().amount : 0;

  return (
    <figure class="day-bars">
      <figcaption>
        {pointed() ? "" : "Most in a day: "}
        <strong>{(pointed() ?? highest()).text}</strong>
        {` on ${dayName((pointed() ?? highest()).day)}`}
      </figcaption>
      <ol
        aria-label={`${props.label} by day`}
        onPointerLeave={() => setPointed(null)}
      >
        <For each={props.days}>
          {(day) => (
            <li
              style={{ "--height": String(height(day)) }}
              data-highest={day === highest() ? "" : undefined}
              onPointerEnter={() => setPointed(day)}
            >
              <span data-slot="visually-hidden">
                {`${dayName(day.day)}: ${day.text}`}
              </span>
            </li>
          )}
        </For>
      </ol>
      <p aria-hidden="true">
        <span>{dayName(props.days[0].day)}</span>
        <span>{dayName(props.days[props.days.length - 1].day)}</span>
      </p>
    </figure>
  );
}
