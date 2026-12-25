import { Button } from "@risinghq/ui/solid/button";
import { Switch as Toggle } from "@risinghq/ui/solid/checkbox";
import { TextareaField } from "@risinghq/ui/solid/field";
import { NumberField } from "@risinghq/ui/solid/number-field";
import { Dialog } from "@risinghq/ui/solid/overlay";
import { PasswordField } from "@risinghq/ui/solid/password-field";
import { Select } from "@risinghq/ui/solid/select";
import {
  For,
  Match,
  Show,
  Switch,
  createSignal,
  createStore,
  snapshot,
} from "solid-js";

import type { Action, Chat, Field, FieldValue } from "./api.ts";
import { reason } from "./words.ts";
import "./ActionDialog.css";

const EMPTY: Record<Field["kind"], FieldValue> = {
  text: "",
  number: 0,
  switch: false,
  choice: "",
  chat: "",
  secret: "",
};

/** The form of an action, or the question before one that cannot be undone. */
export function ActionDialog(props: {
  action: Action;
  /** What the action is for, such as the first cell of its row. */
  subject?: string;
  values?: Record<string, FieldValue>;
  chats: Chat[];
  onSubmit: (input: Record<string, FieldValue>) => Promise<void>;
  onClose: () => void;
}) {
  const [input, setInput] = createStore<Record<string, FieldValue>>(
    initial(
      () => props.action.fields,
      () => props.values,
    ),
  );
  const [error, setError] = createSignal("");
  const [isBusy, setBusy] = createSignal(false);

  const submit = async (event: SubmitEvent) => {
    event.preventDefault();
    if (isBusy()) return;

    const pressed = event.submitter;

    setBusy(true);
    setError("");

    try {
      await props.onSubmit(snapshot(input));
      props.onClose();
    } catch (failure) {
      setError(reason(failure));
      setBusy(false);
      requestAnimationFrame(() => pressed?.focus());
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(isOpen: boolean) => {
        if (!isOpen) props.onClose();
      }}
      title={props.action.confirm ?? props.action.label}
      description={props.subject}
    >
      <form class="action-form" onSubmit={submit}>
        <For each={props.action.fields}>
          {(field) => (
            <Input
              field={field}
              chats={props.chats}
              value={input[field.name]}
              onChange={(value) =>
                setInput((draft) => {
                  draft[field.name] = value;
                })
              }
            />
          )}
        </For>
        <p role="alert">{error()}</p>
        <footer data-slot="overlay-actions">
          <Button type="button" onClick={props.onClose}>
            Cancel
          </Button>
          <Button
            type="submit"
            variant={props.action.confirm ? "danger" : "primary"}
            aria-busy={isBusy() ? "true" : undefined}
          >
            {props.action.label}
          </Button>
        </footer>
      </form>
    </Dialog>
  );
}

function initial(
  fields: () => Field[],
  values: () => Record<string, FieldValue> | undefined,
) {
  return Object.fromEntries(
    fields().map((field) => [
      field.name,
      values()?.[field.name] ?? EMPTY[field.kind],
    ]),
  );
}

function Input(props: {
  field: Field;
  chats: Chat[];
  value: FieldValue;
  onChange: (value: FieldValue) => void;
}) {
  const label = () =>
    props.field.optional
      ? `${props.field.label} (optional)`
      : props.field.label;

  return (
    <Switch
      fallback={
        <TextareaField
          label={label()}
          description={props.field.hint}
          value={String(props.value)}
          onValueChange={(value: string) => props.onChange(value)}
        />
      }
    >
      <Match when={props.field.kind === "number"}>
        <NumberField
          label={label()}
          description={props.field.hint}
          value={Number(props.value)}
          onValueChange={(value: number | null) => props.onChange(value ?? 0)}
        />
      </Match>
      <Match when={props.field.kind === "secret"}>
        <PasswordField
          label={label()}
          description={props.field.hint}
          autoComplete="off"
          value={String(props.value)}
          onValueChange={(value: string) => props.onChange(value)}
        />
      </Match>
      <Match when={props.field.kind === "switch"}>
        <div>
          <Toggle
            checked={props.value === true}
            onCheckedChange={(on: boolean) => props.onChange(on)}
          >
            {label()}
          </Toggle>
          <Show when={props.field.hint}>
            <p class="action-hint">{props.field.hint}</p>
          </Show>
        </div>
      </Match>
      <Match
        when={props.field.kind === "choice" || props.field.kind === "chat"}
      >
        <Select
          label={label()}
          description={props.field.hint}
          placeholder="Choose one"
          options={
            props.field.kind === "chat"
              ? props.chats.map((chat) => ({
                  value: chat.address,
                  label: chat.name,
                }))
              : (props.field.choices ?? [])
          }
          value={String(props.value) || null}
          onValueChange={(value) => props.onChange(value ?? "")}
        />
      </Match>
    </Switch>
  );
}
