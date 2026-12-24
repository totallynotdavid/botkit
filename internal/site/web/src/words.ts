import type { Cell } from "./api.ts";

const PROPER: Record<string, string> = {
  github: "GitHub",
  youtube: "YouTube",
  latex: "LaTeX",
};

/** A feature's name as a title. */
export const titled = (name: string) =>
  PROPER[name] ?? name.charAt(0).toUpperCase() + name.slice(1);

const moment = new Intl.DateTimeFormat("en", {
  day: "numeric",
  month: "short",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

const date = new Intl.DateTimeFormat("en", {
  day: "numeric",
  month: "short",
  year: "numeric",
});

const YEAR = 365 * 24 * 60 * 60 * 1000;

/** A cell as text, with a time in the reader's timezone. */
export function shown(cell: Cell): string {
  if (typeof cell === "number") return cell.toLocaleString("en");
  if (typeof cell === "string") return cell;

  const at = new Date(cell.at);
  const isNear = Math.abs(at.getTime() - Date.now()) < YEAR / 2;
  return (isNear ? moment : date).format(at);
}

/** A cell as something that sorts. */
export const sortable = (cell: Cell) =>
  typeof cell === "object" ? cell.at : cell;

/** A day such as 2026-12-24, which is no moment in any timezone. */
export const dayName = (day: string) =>
  new Date(`${day}T00:00:00Z`).toLocaleDateString("en", {
    day: "numeric",
    month: "short",
    timeZone: "UTC",
  });

export const reason = (error: unknown) =>
  error instanceof Error ? error.message : "The bot could not do that.";
