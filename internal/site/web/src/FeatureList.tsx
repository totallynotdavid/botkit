import { Switch } from "@risinghq/ui/solid/checkbox";
import { For, Show, createMemo } from "solid-js";

import { hasSwitch, type Feature } from "./api.ts";
import { linkTo } from "./route.ts";
import { titled } from "./words.ts";
import "./FeatureList.css";

type Turn = (name: string, on: boolean) => void;

/** Everything the bot can do: with a switch, not set up yet, and always on. */
export function FeatureList(props: { features: Feature[]; onTurn: Turn }) {
  const wholes = createMemo(() => props.features.filter((one) => !one.of));
  const switched = () => wholes().filter(hasSwitch);
  const on = () => switched().filter((one) => one.on).length;

  return (
    <>
      <FeatureGroup
        title="Features"
        about={`${on()} of ${switched().length} on. A change works at once, in every chat.`}
        wholes={switched()}
        features={props.features}
        onTurn={props.onTurn}
      />
      <FeatureGroup
        title="Not set up"
        about="Each needs something before it runs."
        wholes={wholes().filter((one) => one.needs)}
        features={props.features}
        onTurn={props.onTurn}
      />
      <FeatureGroup
        title="Always on"
        about="What the bot is made of. These have no switch."
        wholes={wholes().filter((one) => one.fixed && !one.needs)}
        features={props.features}
        onTurn={props.onTurn}
      />
    </>
  );
}

function FeatureGroup(props: {
  title: string;
  about: string;
  wholes: Feature[];
  /** All features, for the parts of each whole. */
  features: Feature[];
  onTurn: Turn;
}) {
  return (
    <Show when={props.wholes.length > 0}>
      <section class="feature-group">
        <h2>{props.title}</h2>
        <p>{props.about}</p>
        <ul>
          <For each={props.wholes} keyed={(one) => one.name}>
            {(whole) => (
              <li>
                <FeatureRow feature={whole()} isAble onTurn={props.onTurn} />
                <ul>
                  <For
                    each={props.features.filter(
                      (one) => one.of === whole().name,
                    )}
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
      </section>
    </Show>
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
        <h3>
          <Show when={props.feature.page} fallback={name()}>
            <a href={linkTo(props.feature.name)}>{name()}</a>
          </Show>
        </h3>
        <p>
          {props.feature.about}
          <Show when={props.feature.needs}>
            <strong> Needs {props.feature.needs}.</strong>
          </Show>
        </p>
      </div>
      <Show when={hasSwitch(props.feature)}>
        <Switch
          aria-label={name()}
          checked={props.feature.on}
          onCheckedChange={(on: boolean) =>
            props.onTurn(props.feature.name, on)
          }
        />
      </Show>
    </div>
  );
}
