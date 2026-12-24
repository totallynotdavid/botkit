import { Switch } from "@risinghq/ui/solid/checkbox";
import { For, Show, createMemo } from "solid-js";

import type { Feature } from "./api.ts";
import { linkTo } from "./route.ts";
import { titled } from "./words.ts";
import "./FeatureList.css";

type Turn = (name: string, on: boolean) => void;

/** Everything the bot can do, each with its switch and its parts under it. */
export function FeatureList(props: { features: Feature[]; onTurn: Turn }) {
  const wholes = createMemo(() => props.features.filter((one) => !one.of));
  const off = () => wholes().filter((one) => !one.on).length;

  return (
    <>
      <header class="features-head">
        <h1>
          {wholes().length - off()} of {wholes().length} on
        </h1>
        <p>What the bot does now. A change works at once, in every chat.</p>
      </header>
      <ul class="features">
        <For each={wholes()} keyed={(one) => one.name}>
          {(whole) => (
            <li>
              <FeatureRow feature={whole()} isAble onTurn={props.onTurn} />
              <ul>
                <For
                  each={props.features.filter((one) => one.of === whole().name)}
                  keyed={(one) => one.name}
                >
                  {(part) => (
                    <li>
                      <FeatureRow
                        feature={part()}
                        isAble={whole().on}
                        onTurn={props.onTurn}
                      />
                    </li>
                  )}
                </For>
              </ul>
            </li>
          )}
        </For>
      </ul>
    </>
  );
}

function FeatureRow(props: {
  feature: Feature;
  /** False for a part whose whole is off, which does nothing either way. */
  isAble: boolean;
  onTurn: Turn;
}) {
  const name = () => titled(props.feature.name);

  return (
    <div
      class="feature"
      data-off={props.feature.on && props.isAble ? undefined : ""}
    >
      <div>
        <h2>
          <Show when={props.feature.page} fallback={name()}>
            <a href={linkTo(props.feature.name)}>{name()}</a>
          </Show>
        </h2>
        <p>{props.feature.about}</p>
      </div>
      <Switch
        aria-label={name()}
        checked={props.feature.on}
        onCheckedChange={(on: boolean) => props.onTurn(props.feature.name, on)}
      />
    </div>
  );
}
