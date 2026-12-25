// What the bot answers under /site/. The types mirror internal/site.

export type Feature = {
  name: string;
  about: string;
  /** The feature that this one is a part of. */
  of?: string;
  /** Always on, without a switch. */
  fixed?: boolean;
  /** What it cannot run without, and does not have. */
  needs?: string;
  on: boolean;
  page: boolean;
};

export const hasSwitch = (one: Feature) => !one.fixed && !one.needs;

export type Bot = {
  name: string;
  features: Feature[];
  /** It keeps things that can go to another chat. */
  moves?: boolean;
};

export type Account = {
  service: string;
  name?: string;
  handle?: string;
  connected: boolean;
  /** What the operator has to do. Without it, the bot connects by itself. */
  remedy?: string;
};

export type Glance = { feature: string; figures: Figure[]; page: boolean };

export type Overview = { accounts: Account[]; glances: Glance[] };

export type Figure = {
  label: string;
  value: string;
  of?: string;
  used?: number;
};

export type Days = {
  unit: string;
  decimals: number;
  bars: { day: string; amount: number }[];
};

export type Cell = string | number | { at: string };

export type Row = {
  id: string;
  cells: Cell[];
  values?: Record<string, FieldValue>;
};

export type FieldValue = string | number | boolean | null;

export type Field = {
  name: string;
  label: string;
  hint?: string;
  kind: "text" | "number" | "switch" | "choice" | "chat" | "secret";
  choices?: string[];
  optional?: boolean;
};

export type Action = { label: string; confirm?: string; fields: Field[] };

export type Section = {
  title: string;
  about?: string;
  figures?: Figure[];
  days?: Days;
  columns?: string[];
  rows: Row[];
  empty?: string;
  pictures?: boolean;
  /** What the forms of the actions start with. */
  values?: Record<string, FieldValue>;
  actions?: Action[];
  rowActions?: Action[];
};

export type Chat = { address: string; name: string };

export type Page = { sections: Section[]; chats?: Chat[] };

export type Cargo = { chats: Chat[]; stays: { title: string; why: string }[] };

export type Load = {
  id: string;
  label: string;
  detail?: string;
  at?: { at: string };
};

export type Kind = { title: string; onlyMoves?: boolean; loads: Load[] };

type Chosen = { kind: string; id: string };

/** The password is missing or no longer the bot's. */
export class SignedOut extends Error {}

async function ask<T>(method: string, path: string, body?: unknown) {
  const response = await fetch(`/site/${path}`, {
    method,
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  }).catch(() => {
    throw new Error("The bot does not answer. It may be restarting.");
  });
  const answer = await response.json().catch(() => ({}));

  if (response.status === 401) throw new SignedOut(answer.error);
  if (!response.ok) {
    throw new Error(answer.error ?? "The bot could not do that.");
  }

  return answer as T;
}

const part = encodeURIComponent;

export const getBot = () => ask<Bot>("GET", "bot");

export const getOverview = () => ask<Overview>("GET", "overview");

export const getPage = (feature: string) =>
  ask<Page>("GET", `pages/${part(feature)}`);

export const signIn = (password: string) =>
  ask("POST", "session", { password });

export const signOut = () => ask("DELETE", "session");

export const turn = (feature: string, on: boolean) =>
  ask<Bot>("PUT", `features/${part(feature)}`, { on });

export const act = (
  target: { feature: string; section: string; action: string; row?: string },
  input: Record<string, FieldValue>,
) =>
  ask<{ said: string }>(
    "POST",
    `pages/${part(target.feature)}/${part(target.section)}/${part(target.action)}`,
    { row: target.row, input },
  );

export const getCargo = () => ask<Cargo>("GET", "cargo");

export const getCargoOf = (chat: string) =>
  ask<{ kinds: Kind[] }>("GET", `cargo/${part(chat)}`);

export const carry = (
  from: string,
  trip: { to: string; copy: boolean; loads: Chosen[] },
) =>
  ask<{ done: number; left: (Chosen & { why: string })[] }>(
    "POST",
    `cargo/${part(from)}`,
    trip,
  );

export const pictureOf = (feature: string, section: string, row: string) =>
  `/site/pictures/${part(feature)}/${part(section)}?row=${part(row)}`;
