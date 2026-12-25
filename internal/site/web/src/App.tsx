import { Button } from "@risinghq/ui/solid/button";
import { Spinner } from "@risinghq/ui/solid/elements";
import { Toaster, toast } from "@risinghq/ui/solid/overlay";
import {
  Errored,
  Loading,
  Match,
  Show,
  Switch,
  action,
  createEffect,
  createMemo,
  createOptimistic,
  onSettled,
  refresh,
} from "solid-js";

import { SignedOut, getBot, signOut, turn } from "./api.ts";
import { FeatureList } from "./FeatureList.tsx";
import { FeaturePage } from "./FeaturePage.tsx";
import { Frame } from "./Frame.tsx";
import { Move } from "./Move.tsx";
import { Overview } from "./Overview.tsx";
import { HOME, MOVE, feature, followLinks, path } from "./route.ts";
import { SignIn } from "./SignIn.tsx";
import { reason, titled } from "./words.ts";
import "./App.css";

export function App() {
  onSettled(followLinks);

  return (
    <>
      <Errored
        fallback={(error, reset) => (
          <Failed
            error={error()}
            retry={() => {
              reset();
              focusScreen();
            }}
          />
        )}
      >
        <Loading fallback={<Waiting />}>
          <Site />
        </Loading>
      </Errored>
      <Toaster />
    </>
  );
}

function Waiting() {
  return (
    <main class="alone">
      <Spinner label="Asking the bot" />
    </main>
  );
}

function Failed(props: { error: unknown; retry: () => void }) {
  return (
    <Show
      when={!(props.error instanceof SignedOut)}
      fallback={<SignIn onDone={props.retry} />}
    >
      <main class="alone">
        <p role="alert">{reason(props.error)}</p>
        <Button onClick={props.retry}>Try again</Button>
      </main>
    </Show>
  );
}

/** How long a screen may take to show, which is what the bot gives a request. */
const PATIENCE = 30_000;

/**
 * Moves the focus off what a new screen replaced, so that Tab starts there. It
 * waits for the screen, and leaves the focus where a person has put it since.
 */
function focusScreen(until = performance.now() + PATIENCE) {
  requestAnimationFrame(() => {
    const screen = document.getElementById("main");

    if (!screen && performance.now() < until) {
      focusScreen(until);
    } else if (document.activeElement === document.body) {
      screen?.focus();
    }
  });
}

function Site() {
  const bot = createMemo(() => getBot());
  const [turned, setTurned] = createOptimistic<Record<string, boolean>>({});

  const features = createMemo(() =>
    bot().features.map((one) => ({ ...one, on: turned()[one.name] ?? one.on })),
  );
  const open = createMemo(() =>
    features().find((one) => one.name === feature()),
  );

  const change = action(function* (name: string, on: boolean) {
    setTurned((before) => ({ ...before, [name]: on }));

    try {
      yield turn(name, on);
    } catch (error) {
      toast.error(reason(error));
    }

    refresh(bot);
  });

  const leave = async () => {
    await signOut().catch(() => {});
    location.assign(HOME);
  };

  createEffect(
    () => ({
      name: bot().name,
      screen: path() === MOVE ? "Move data" : titled(feature()),
    }),
    ({ name, screen }, before) => {
      document.title = screen ? `${screen} · ${name}` : name;
      if (before) focusScreen();
    },
  );

  return (
    <Frame bot={bot().name} moves={bot().moves} onLeave={leave}>
      <Switch
        fallback={
          <>
            <Overview />
            <FeatureList features={features()} onTurn={change} />
          </>
        }
      >
        <Match when={path() === MOVE}>
          <Move />
        </Match>
        <Match when={open()} keyed={false}>
          {(one) => <FeaturePage feature={one()} onTurn={change} />}
        </Match>
      </Switch>
    </Frame>
  );
}
