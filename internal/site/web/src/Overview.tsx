import { Button } from "@risinghq/ui/solid/button";
import { Spinner } from "@risinghq/ui/solid/elements";
import { Errored, For, Loading, Show, createMemo } from "solid-js";

import { getOverview, type Account, type Glance } from "./api.ts";
import { linkTo } from "./route.ts";
import { reason } from "./words.ts";
import "./Overview.css";

/** Whether the bot is online, as whom, and what it has done and kept. */
export function Overview() {
  return (
    <Errored
      fallback={(error, reset) => (
        <div class="overview" role="alert">
          <h1>No overview</h1>
          <p>{reason(error())}</p>
          <Button onClick={reset}>Try again</Button>
        </div>
      )}
    >
      <Loading
        fallback={
          <div class="overview">
            <Spinner label="Asking how the bot is" />
          </div>
        }
      >
        <State />
      </Loading>
    </Errored>
  );
}

function State() {
  const overview = createMemo(() => getOverview());
  const glances = () => overview().glances;

  return (
    <div class="overview">
      <h1>{state(overview().accounts)}</h1>
      <ul class="accounts">
        <For each={overview().accounts}>
          {(account) => <AccountLine account={account} />}
        </For>
      </ul>
      <Show when={glances().length > 0}>
        <Glances glances={glances()} />
      </Show>
    </div>
  );
}

/** The state of the bot in a few words, which name the service that is down. */
function state(accounts: Account[]) {
  const down = accounts.filter((one) => !one.connected);

  if (down.length === 0) return "Online";
  if (down.length === accounts.length) return "Offline";

  return `Offline on ${down.map((one) => one.service).join(" and ")}`;
}

function AccountLine(props: { account: Account }) {
  const identity = () =>
    [props.account.name, props.account.handle].filter(Boolean).join(", ");

  return (
    <li data-down={props.account.connected ? undefined : ""}>
      <strong>{props.account.service}</strong>
      <Show when={identity()}> as {identity()}</Show>
      <Show when={!props.account.connected}>
        <p>
          Not connected:{" "}
          {props.account.remedy ?? "the bot tries again by itself"}.
        </p>
      </Show>
    </li>
  );
}

/** The figures in two columns, where those of one feature stay together. */
function Glances(props: { glances: Glance[] }) {
  const shortestFirst = () =>
    props.glances.toSorted((a, b) => a.figures.length - b.figures.length);
  const figures = createMemo(() =>
    shortestFirst().flatMap((glance) =>
      glance.figures.map((figure) => ({ glance, figure })),
    ),
  );

  return (
    <dl class="glances" aria-label="At a glance">
      <For each={figures()}>
        {({ glance, figure }) => (
          <div>
            <dt>
              <Show when={glance.page} fallback={figure.label}>
                <a href={linkTo(glance.feature)}>{figure.label}</a>
              </Show>
            </dt>
            <dd>{figure.value}</dd>
          </div>
        )}
      </For>
    </dl>
  );
}
