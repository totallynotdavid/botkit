import { Button } from "@risinghq/ui/solid/button";
import { SchemeToggle } from "@risinghq/ui/solid/prefs";
import { SkipLink } from "@risinghq/ui/solid/shell";
import type { JSX } from "@solidjs/web";

import { HOME } from "./route.ts";
import "./Frame.css";

export function Frame(props: {
  bot: string;
  onLeave: () => void;
  children: JSX.Element;
}) {
  return (
    <div class="frame">
      <SkipLink />
      <header class="frame-bar">
        <a href={HOME}>{props.bot}</a>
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
