import { Switch } from "@risinghq/ui/solid/checkbox";
import { Spinner } from "@risinghq/ui/solid/elements";
import { For, Loading, Show, createMemo, refresh } from "solid-js";

import { getPage, hasSwitch, type Feature } from "./api.ts";
import { HOME } from "./route.ts";
import { SectionView } from "./SectionView.tsx";
import { titled } from "./words.ts";
import "./FeaturePage.css";

/** One feature: its switch, and what it keeps. */
export function FeaturePage(props: {
  feature: Feature;
  onTurn: (name: string, on: boolean) => void;
}) {
  const name = createMemo(() => props.feature.name);

  return (
    <>
      <header class="feature-head">
        <a href={HOME}>Overview</a>
        <h1>{titled(name())}</h1>
        <p>{props.feature.about}</p>
        <Show when={hasSwitch(props.feature)}>
          <Switch
            checked={props.feature.on}
            onCheckedChange={(on: boolean) => props.onTurn(name(), on)}
          >
            {props.feature.on ? "On" : "Off"}
          </Switch>
        </Show>
        <Show when={props.feature.needs}>
          <p>Needs {props.feature.needs}.</p>
        </Show>
      </header>
      <Show when={props.feature.page}>
        <Loading on={name()} fallback={<Spinner label="Reading" />}>
          <Sections feature={name()} />
        </Loading>
      </Show>
    </>
  );
}

function Sections(props: { feature: string }) {
  const page = createMemo(() => getPage(props.feature));

  return (
    <For each={page().sections} keyed={(one) => one.title}>
      {(section) => (
        <SectionView
          feature={props.feature}
          section={section()}
          chats={page().chats ?? []}
          onChange={() => refresh(page)}
        />
      )}
    </For>
  );
}
