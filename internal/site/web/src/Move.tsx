import { Button } from "@risinghq/ui/solid/button";
import { Checkbox, Switch } from "@risinghq/ui/solid/checkbox";
import { Spinner } from "@risinghq/ui/solid/elements";
import { Select } from "@risinghq/ui/solid/select";
import {
  For,
  Loading,
  Show,
  createMemo,
  createSignal,
  refresh,
} from "solid-js";

import {
  carry,
  getCargo,
  getCargoOf,
  type Cargo,
  type Chat,
  type Kind,
  type Load,
} from "./api.ts";
import { HOME } from "./route.ts";
import { reason, shown } from "./words.ts";
import "./Move.css";

/** Takes what the bot keeps for one group to another. */
export function Move() {
  const cargo = createMemo(() => getCargo());

  return (
    <>
      <header class="move-head">
        <a href={HOME}>Overview</a>
        <h1>Move data</h1>
        <p>Take what the bot keeps for one group to another.</p>
      </header>
      <Show
        when={cargo().chats.length > 1}
        fallback={<p>The bot has to be in two groups first.</p>}
      >
        <Trip chats={cargo().chats} />
      </Show>
      <Stays stays={cargo().stays} />
    </>
  );
}

function Trip(props: { chats: Chat[] }) {
  const [from, setFrom] = createSignal("");
  const [to, setTo] = createSignal("");

  const options = (without: string) =>
    props.chats
      .filter((chat) => chat.address !== without)
      .map((chat) => ({ value: chat.address, label: chat.name }));

  const leaveFrom = (chat: string) => {
    setFrom(chat);
    if (chat === to()) setTo("");
  };

  return (
    <>
      <div class="move-chats">
        <Select
          label="From"
          placeholder="Choose a group"
          options={options("")}
          value={from() || null}
          onValueChange={(chat) => leaveFrom(chat ?? "")}
        />
        <Select
          label="To"
          placeholder="Choose a group"
          options={options(from())}
          value={to() || null}
          onValueChange={(chat) => setTo(chat ?? "")}
        />
      </div>
      <Show when={from()} keyed>
        {(chat) => (
          <Loading fallback={<Spinner label="Reading" />}>
            <Luggage from={chat} to={to()} />
          </Loading>
        )}
      </Show>
    </>
  );
}

/** Tells a thing from every other of its group. */
const keyOf = (kind: Kind, load: Load) => JSON.stringify([kind.title, load.id]);

const things = (count: number) => (count === 1 ? "1 thing" : `${count} things`);

/** What a group has, and the button that takes the chosen things away. */
function Luggage(props: { from: string; to: string }) {
  const cargo = createMemo(() => getCargoOf(props.from));
  const [chosen, setChosen] = createSignal<ReadonlySet<string>>(new Set());
  const [whys, setWhys] = createSignal<ReadonlyMap<string, string>>(new Map());
  const [isCopy, setCopy] = createSignal(false);
  const [isBusy, setBusy] = createSignal(false);
  const [said, setSaid] = createSignal("");
  const [error, setError] = createSignal("");

  const taken = createMemo(() =>
    cargo()
      .kinds.filter((kind) => !(isCopy() && kind.onlyMoves))
      .flatMap((kind) =>
        kind.loads
          .filter((load) => chosen().has(keyOf(kind, load)))
          .map((load) => ({ kind: kind.title, id: load.id })),
      ),
  );

  const choose = (keys: string[], isChosen: boolean) =>
    setChosen((before) => {
      const after = new Set(before);
      for (const key of keys) {
        if (isChosen) after.add(key);
        else after.delete(key);
      }
      return after;
    });

  const go = async () => {
    if (isBusy()) return;

    const loads = taken();
    const verb = isCopy() ? "Copied" : "Moved";

    setBusy(true);
    setSaid("");
    setError("");

    try {
      const { done, left } = await carry(props.from, {
        to: props.to,
        copy: isCopy(),
        loads,
      });
      const why = left.map(
        (one) => [JSON.stringify([one.kind, one.id]), one.why] as const,
      );

      setWhys(new Map(why));
      setChosen(new Set(why.map(([key]) => key)));
      setSaid(
        left.length
          ? `${verb} ${done} of ${things(loads.length)}.`
          : `${verb} ${things(done)}.`,
      );
      refresh(cargo);
    } catch (failure) {
      setError(reason(failure));
    }

    setBusy(false);
  };

  return (
    <>
      <Show
        when={cargo().kinds.length > 0}
        fallback={<p class="move-none">This group has nothing to move.</p>}
      >
        <For each={cargo().kinds} keyed={(kind) => kind.title}>
          {(kind) => (
            <Loads
              kind={kind()}
              isStuck={isCopy() && kind().onlyMoves === true}
              chosen={chosen()}
              whys={whys()}
              onChoose={choose}
            />
          )}
        </For>
      </Show>
      <footer class="move-bar">
        <p role="status">{said()}</p>
        <p role="alert">{error()}</p>
        <Show when={cargo().kinds.length > 0}>
          <Switch
            checked={isCopy()}
            onCheckedChange={(on: boolean) => setCopy(on)}
          >
            Leave a copy
          </Switch>
          <Button
            variant="primary"
            aria-busy={isBusy() ? "true" : undefined}
            onClick={go}
          >
            {isCopy() ? "Copy" : "Move"}
            {taken().length > 0 ? ` ${things(taken().length)}` : ""}
          </Button>
        </Show>
      </footer>
    </>
  );
}

function Loads(props: {
  kind: Kind;
  /** It cannot be copied, and a copy is what the operator wants. */
  isStuck: boolean;
  chosen: ReadonlySet<string>;
  whys: ReadonlyMap<string, string>;
  onChoose: (keys: string[], isChosen: boolean) => void;
}) {
  const keys = createMemo(() =>
    props.kind.loads.map((load) => keyOf(props.kind, load)),
  );

  return (
    <fieldset class="move-kind" disabled={props.isStuck}>
      <legend>{props.kind.title}</legend>
      <Show when={props.isStuck}>
        <p>It can be moved, but not copied.</p>
      </Show>
      <Show when={props.kind.loads.length > 1}>
        <Checkbox
          disabled={props.isStuck}
          checked={keys().every((key) => props.chosen.has(key))}
          onCheckedChange={(on) => props.onChoose(keys(), on === true)}
        >
          All {props.kind.loads.length}
        </Checkbox>
      </Show>
      <ul>
        <For each={props.kind.loads} keyed={(load) => load.id}>
          {(load) => (
            <li>
              <Checkbox
                disabled={props.isStuck}
                checked={props.chosen.has(keyOf(props.kind, load()))}
                onCheckedChange={(on) =>
                  props.onChoose([keyOf(props.kind, load())], on === true)
                }
              >
                <span>
                  {load().label}
                  <small>{about(load())}</small>
                </span>
              </Checkbox>
              <Show when={props.whys.get(keyOf(props.kind, load()))}>
                {(why) => <p>{why()}</p>}
              </Show>
            </li>
          )}
        </For>
      </ul>
    </fieldset>
  );
}

const about = (load: Load) =>
  [load.detail, load.at && shown(load.at)].filter(Boolean).join(" · ");

function Stays(props: { stays: Cargo["stays"] }) {
  return (
    <Show when={props.stays.length > 0}>
      <section class="move-stays">
        <h2>What stays</h2>
        <dl>
          <For each={props.stays}>
            {(one) => (
              <div>
                <dt>{one.title}</dt>
                <dd>{one.why}</dd>
              </div>
            )}
          </For>
        </dl>
      </section>
    </Show>
  );
}
