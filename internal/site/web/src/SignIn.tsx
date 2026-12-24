import { Button } from "@risinghq/ui/solid/button";
import { PasswordField } from "@risinghq/ui/solid/password-field";
import { createSignal } from "solid-js";

import { signIn } from "./api.ts";
import { reason } from "./words.ts";
import "./SignIn.css";

export function SignIn(props: { onDone: () => void }) {
  const [password, setPassword] = createSignal("");
  const [error, setError] = createSignal("");
  const [isBusy, setBusy] = createSignal(false);

  const submit = async (event: SubmitEvent) => {
    event.preventDefault();
    if (isBusy()) return;

    setBusy(true);
    setError("");

    try {
      await signIn(password());
      props.onDone();
    } catch (failure) {
      setError(reason(failure));
    } finally {
      setBusy(false);
    }
  };

  return (
    <main class="alone">
      <form class="sign-in" onSubmit={submit}>
        <h1>Sign in to your bot</h1>
        <PasswordField
          label="Password"
          description="It is BOTKIT_SITE_PASSWORD in the settings of the bot."
          autoComplete="current-password"
          error={error()}
          value={password()}
          onValueChange={setPassword}
        />
        <Button
          type="submit"
          variant="primary"
          aria-busy={isBusy() ? "true" : undefined}
        >
          Sign in
        </Button>
      </form>
    </main>
  );
}
