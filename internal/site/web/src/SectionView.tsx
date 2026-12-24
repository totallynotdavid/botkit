import { Button } from "@risinghq/ui/solid/button";
import { DataTable, type Column } from "@risinghq/ui/solid/data-table";
import { toast } from "@risinghq/ui/solid/overlay";
import {
  For,
  Match,
  Show,
  Switch,
  createEffect,
  createMemo,
  createSignal,
} from "solid-js";

import {
  act,
  pictureOf,
  type Action,
  type Cell,
  type Chat,
  type FieldValue,
  type Figure,
  type Row,
  type Section,
} from "./api.ts";
import { ActionDialog } from "./ActionDialog.tsx";
import { DayBars } from "./DayBars.tsx";
import { reason, shown, sortable } from "./words.ts";
import "./SectionView.css";

/** How many rows are quicker to search than to read. */
const MANY = 10;

/** How many letters are too many for one line of a table. */
const LONG = 32;

type Asked = { action: Action; row?: Row };

/** Draws a section from its description, which any module can give. */
export function SectionView(props: {
  feature: string;
  section: Section;
  chats: Chat[];
  onChange: () => void;
}) {
  const [asked, setAsked] = createSignal<Asked | null>(null);
  let heading!: HTMLHeadingElement;
  let hasActed = false;

  // New rows replace the button that was pressed, and the focus goes with it.
  createEffect(
    () => props.section.rows,
    () => {
      if (!hasActed) return;
      hasActed = false;

      requestAnimationFrame(() => {
        if (document.activeElement === document.body) heading.focus();
      });
    },
  );

  const run = async (
    { action, row }: Asked,
    input: Record<string, FieldValue>,
  ) => {
    const target = {
      feature: props.feature,
      section: props.section.title,
      action: action.label,
      row: row?.id,
    };
    const { said } = await act(target, input);

    toast(said);
    hasActed = true;
    props.onChange();
  };

  const start = (action: Action, row?: Row) => {
    if (action.confirm || action.fields.length > 0) {
      setAsked({ action, row });
      return;
    }

    run({ action, row }, {}).catch((error) => toast.error(reason(error)));
  };

  return (
    <section class="part">
      <header>
        <h2 ref={heading} tabindex="-1">
          {props.section.title}
        </h2>
        <Show when={props.section.about}>
          <p>{props.section.about}</p>
        </Show>
        <div>
          <For each={props.section.actions ?? []}>
            {(action) => (
              <Button onClick={() => start(action)}>{action.label}</Button>
            )}
          </For>
        </div>
      </header>

      <Show when={props.section.figures}>
        {(figures) => <Figures figures={figures()} />}
      </Show>

      <Show when={props.section.days}>
        {(days) => <DayBars label={props.section.title} days={days()} />}
      </Show>

      <Switch>
        <Match when={props.section.rows.length === 0}>
          <Show when={props.section.empty}>
            <p class="part-empty">{props.section.empty}</p>
          </Show>
        </Match>
        <Match when={props.section.pictures}>
          <Pictures {...props} onAct={start} />
        </Match>
        <Match when={true}>
          <Rows section={props.section} onAct={start} />
        </Match>
      </Switch>

      <Show when={asked()} keyed>
        {(one) => (
          <ActionDialog
            action={one.action}
            subject={one.row && shown(one.row.cells[0])}
            values={one.row?.values}
            chats={props.chats}
            onSubmit={(input) => run(one, input)}
            onClose={() => setAsked(null)}
          />
        )}
      </Show>
    </section>
  );
}

/** How near a limit is: colour is only for what may need the operator. */
const levelOf = (used: number) =>
  used >= 0.95 ? "danger" : used >= 0.8 ? "warning" : undefined;

function Figures(props: { figures: Figure[] }) {
  return (
    <dl class="figures">
      <For each={props.figures}>
        {(one) => (
          <div>
            <dt>{one.label}</dt>
            <dd>
              <strong>{one.value}</strong>
              <Show when={one.of}> of {one.of}</Show>
            </dd>
            <Show when={one.of}>
              <span
                class="used"
                data-level={levelOf(one.used ?? 0)}
                style={{ "--used": String(Math.min(1, one.used ?? 0)) }}
              />
            </Show>
          </div>
        )}
      </For>
    </dl>
  );
}

function CellText(props: { cell: Cell }) {
  const text = () => shown(props.cell);

  return (
    <span class="cell" data-long={text().length > LONG ? "" : undefined}>
      {text()}
    </span>
  );
}

type OnAct = (action: Action, row: Row) => void;

function RowActions(props: { actions?: Action[]; row: Row; onAct: OnAct }) {
  return (
    <span class="row-actions">
      <For each={props.actions ?? []}>
        {(action) => (
          <Button
            variant="ghost"
            aria-label={`${action.label}: ${shown(props.row.cells[0])}`}
            onClick={() => props.onAct(action, props.row)}
          >
            {action.label}
          </Button>
        )}
      </For>
    </span>
  );
}

function Rows(props: { section: Section; onAct: OnAct }) {
  const columns = createMemo(() => {
    const read: Column<Row>[] = (props.section.columns ?? []).map(
      (header, index) => ({
        // Every column reads the cells, and its place in them tells it apart.
        key: `cells.${index}` as keyof Row & string,
        header,
        cell: (row) => <CellText cell={row.cells[index]} />,
        sort: (one, other) => {
          const [a, b] = [one, other].map((row) => sortable(row.cells[index]));
          return typeof a === "number" && typeof b === "number"
            ? a - b
            : String(a).localeCompare(String(b));
        },
        align:
          typeof props.section.rows[0]?.cells[index] === "number"
            ? "end"
            : undefined,
      }),
    );

    if (!props.section.rowActions?.length) return read;

    return [
      ...read,
      {
        key: "id" as const,
        header: <span data-slot="visually-hidden">Actions</span>,
        cell: (row: Row) => (
          <RowActions
            actions={props.section.rowActions}
            row={row}
            onAct={props.onAct}
          />
        ),
        align: "end" as const,
      },
    ];
  });

  const search = (row: Row, query: string) =>
    row.cells.some((cell) => shown(cell).toLowerCase().includes(query));

  return (
    <DataTable
      label={props.section.title}
      rows={props.section.rows}
      rowKey={(row) => row.id}
      columns={columns()}
      search={props.section.rows.length > MANY ? search : undefined}
      searchPlaceholder={`Search ${props.section.title.toLowerCase()}`}
      empty={(query) => `Nothing matches “${query}”.`}
      pageSize={20}
      stack
    />
  );
}

function Pictures(props: { feature: string; section: Section; onAct: OnAct }) {
  return (
    <ul class="pictures">
      <For each={props.section.rows} keyed={(row) => row.id}>
        {(row) => (
          <li>
            <img
              src={pictureOf(props.feature, props.section.title, row().id)}
              alt=""
              loading="lazy"
            />
            <For each={row().cells} keyed={false}>
              {(cell) => <span class="cell">{shown(cell())}</span>}
            </For>
            <RowActions
              actions={props.section.rowActions}
              row={row()}
              onAct={props.onAct}
            />
          </li>
        )}
      </For>
    </ul>
  );
}
