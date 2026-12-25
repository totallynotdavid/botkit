import { Button } from "@risinghq/ui/solid/button";
import { SchemeToggle } from "@risinghq/ui/solid/prefs";
import { SkipLink } from "@risinghq/ui/solid/shell";
import type { JSX } from "@solidjs/web";
import { Show } from "solid-js";

import { HOME, MOVE } from "./route.ts";
import "./Frame.css";

export function Frame(props: {
  bot: string;
  /** Things can go from one chat to another. */
  moves?: boolean;
  onLeave: () => void;
  children: JSX.Element;
}) {
  return (
    <div class="frame">
      <SkipLink />
      <header class="frame-bar">
        <a href={HOME}>{props.bot}</a>
        <Show when={props.moves}>
          <a href={MOVE}>Move data</a>
        </Show>
        <SchemeToggle />
        <Button variant="ghost" onClick={props.onLeave}>
          Sign out
        </Button>
      </header>
      <main id="main" tabindex="-1">
        {props.children}
      </main>
    </div>
  );
}
