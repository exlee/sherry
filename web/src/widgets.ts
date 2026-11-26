// Input widgets declared by "# @type NAME" lines.

import { joinPicked, matches, picked } from "./choices.ts";
import type { Choice, Widget } from "./protocol.ts";
import { t } from "./i18n.ts";

export type SetValue = (name: string, value: string) => void;

// Delay before a typed value is sent. Sliders send at most once per frame.
export const TYPING_DELAY = 250;

// Class of a widget that has no value yet. The cells that read it wait.
const UNSET = "widget-unset";
// Class of a widget whose attributes wait for their expressions.
const PENDING = "widget-pending";
// Class of a widget whose last value failed its validate= check.
const INVALID = "widget-invalid";

export type Invalid = () => Record<string, string>;

interface Bound {
  name: string;
  label: HTMLElement;
  error: HTMLElement;
  set(value: string): void;
}

export class WidgetPanel {
  readonly root = document.createElement("div");
  private bound: Bound[] = [];
  // values are the widget values of the last render or update.
  values: Record<string, string> = {};

  constructor(
    private readonly send: SetValue,
    private readonly invalid: Invalid,
  ) {
    this.root.className = "widgets";
  }

  render(widgets: Widget[], values: Record<string, string>): void {
    this.values = values;
    this.root.replaceChildren();
    this.bound = [];
    this.root.hidden = widgets.length === 0;
    for (const widget of widgets) {
      const box = document.createElement("div");
      box.className = "widget-box";
      const group = widget.type === "radio" || widget.type === "multiselect";
      const label = document.createElement(group ? "div" : "label");
      if (group) label.setAttribute("role", "group");
      label.className = `widget widget-${widget.type}`;
      const name = document.createElement("span");
      name.className = "widget-label";
      name.textContent = widget.attrs.label || widget.name;
      name.title = `$${widget.name}`;
      const value = values[widget.name];
      label.classList.toggle(UNSET, value === undefined);
      label.classList.toggle(PENDING, widget.pending === true);
      const error = document.createElement("div");
      error.className = "widget-error";
      const control = this.control(widget, label, error, value);
      if (widget.pending) {
        for (const node of [control, ...control.querySelectorAll("input, select, textarea, button")]) {
          if (node.matches("input, select, textarea, button")) node.setAttribute("disabled", "");
        }
      }
      label.append(name, control);
      box.append(label, error);
      this.root.append(box);
    }
    this.showInvalid();
  }

  update(values: Record<string, string>): void {
    this.values = values;
    for (const bound of this.bound) {
      const value = values[bound.name];
      if (value === undefined) continue;
      bound.label.classList.remove(UNSET);
      bound.set(value);
    }
    this.showInvalid();
  }

  // showInvalid shows the output of a failed validate= check under the
  // widget.
  private showInvalid(): void {
    const invalid = this.invalid();
    for (const bound of this.bound) {
      const message = invalid[bound.name];
      bound.label.classList.toggle(INVALID, message !== undefined);
      bound.error.textContent = message ?? "";
    }
  }

  // control builds the input. value is undefined while the widget has no
  // value: text inputs then send on Enter or blur only, so that a waiting
  // cell does not run on a half-typed value.
  private control(widget: Widget, label: HTMLElement, error: HTMLElement, value: string | undefined): HTMLElement {
    const send = (v: string) => this.send(widget.name, v);
    const unset = () => label.classList.contains(UNSET);
    const bind = (set: (value: string) => void) => this.bound.push({ name: widget.name, label, error, set });
    switch (widget.type) {
      case "slider": {
        const wrap = document.createElement("span");
        wrap.className = "slider";
        const input = document.createElement("input");
        input.type = "range";
        input.min = widget.attrs.min ?? "0";
        input.max = widget.attrs.max ?? "100";
        input.step = widget.attrs.step ?? "1";
        if (value !== undefined) input.value = value;
        const shown = document.createElement("output");
        shown.textContent = value ?? "–";
        let frame = 0;
        input.addEventListener("input", () => {
          shown.textContent = input.value;
          cancelAnimationFrame(frame);
          frame = requestAnimationFrame(() => send(input.value));
        });
        wrap.append(input, shown);
        bind((v) => {
          if (document.activeElement !== input) input.value = v;
          shown.textContent = v;
        });
        return wrap;
      }
      case "checkbox": {
        const input = document.createElement("input");
        input.type = "checkbox";
        input.checked = value === "true";
        input.indeterminate = value === undefined;
        input.addEventListener("change", () => send(input.checked ? "true" : "false"));
        bind((v) => {
          input.indeterminate = false;
          input.checked = v === "true";
        });
        return input;
      }
      case "toggle": {
        const button = document.createElement("button");
        button.type = "button";
        button.className = "toggle";
        button.setAttribute("role", "switch");
        const track = document.createElement("span");
        track.className = "toggle-track";
        track.append(Object.assign(document.createElement("span"), { className: "toggle-knob" }));
        const state = document.createElement("span");
        state.className = "toggle-state";
        button.append(track, state);
        const show = (v: string | undefined) => {
          button.setAttribute("aria-checked", v === undefined ? "mixed" : String(v === "true"));
          state.textContent = v === undefined ? "–" : v === "true" ? t("widget.on") : t("widget.off");
        };
        show(value);
        button.addEventListener("click", () => {
          const next = button.getAttribute("aria-checked") === "true" ? "false" : "true";
          show(next);
          send(next);
        });
        bind(show);
        return button;
      }
      case "option": {
        const select = document.createElement("select");
        const placeholder = document.createElement("option");
        placeholder.value = "";
        placeholder.disabled = true;
        placeholder.textContent = widget.attrs.placeholder || t("widget.choose");
        placeholder.hidden = value !== undefined;
        select.append(placeholder);
        const nodes = choicesOf(widget).map((choice) => {
          const node = document.createElement("option");
          node.value = choice.value;
          node.textContent = choice.label;
          select.append(node);
          return { choice, node };
        });
        select.value = value ?? "";
        select.addEventListener("change", () => send(select.value));
        bind((v) => {
          placeholder.hidden = true;
          select.value = v;
        });
        return withSearch(widget, select, (query) => {
          for (const { choice, node } of nodes) node.hidden = !matches(choice, query);
        });
      }
      case "radio":
      case "multiselect": {
        const list = document.createElement("div");
        list.className = "choice-list";
        const multi = widget.type === "multiselect";
        const group = `widget-${widget.name}-${Math.random().toString(36).slice(2)}`;
        const rows = choicesOf(widget).map((choice) => {
          const row = document.createElement("label");
          row.className = "choice";
          const input = document.createElement("input");
          input.type = multi ? "checkbox" : "radio";
          input.name = group;
          input.value = choice.value;
          const text = document.createElement("span");
          text.textContent = choice.label;
          if (choice.label !== choice.value) row.title = choice.value;
          row.append(input, text);
          list.append(row);
          return { choice, row, input };
        });
        const show = (v: string | undefined) => {
          const chosen = multi ? picked(v) : new Set(v === undefined ? [] : [v]);
          for (const { choice, input } of rows) input.checked = chosen.has(choice.value);
        };
        show(value);
        list.addEventListener("change", () => {
          const checked = rows.filter(({ input }) => input.checked).map(({ choice }) => choice.value);
          send(multi ? joinPicked(choicesOf(widget), new Set(checked)) : (checked[0] ?? ""));
        });
        bind(show);
        return withSearch(widget, list, (query) => {
          for (const { choice, row } of rows) row.hidden = !matches(choice, query);
        });
      }
      case "textarea":
      case "text":
      case "number": {
        const input = widget.type === "textarea" ? document.createElement("textarea") : document.createElement("input");
        if (input instanceof HTMLInputElement) input.type = widget.type === "number" ? "number" : "text";
        input.value = value ?? "";
        input.placeholder = widget.attrs.placeholder ?? "";
        let timer = 0;
        input.addEventListener("input", () => {
          clearTimeout(timer);
          if (unset()) return;
          timer = window.setTimeout(() => send(input.value), TYPING_DELAY);
        });
        input.addEventListener("change", () => {
          clearTimeout(timer);
          send(input.value);
        });
        bind((v) => {
          if (document.activeElement !== input) input.value = v;
        });
        return input;
      }
    }
  }
}

function choicesOf(widget: Widget): Choice[] {
  return widget.choices ?? [];
}

// withSearch puts a search box above control when the widget has search=.
// filter hides the choices that the query does not match.
function withSearch(widget: Widget, control: HTMLElement, filter: (query: string) => void): HTMLElement {
  if (widget.attrs.search === undefined) return control;
  const wrap = document.createElement("span");
  wrap.className = "choice-search";
  const search = document.createElement("input");
  search.type = "search";
  search.placeholder = t("widget.search");
  search.addEventListener("input", () => filter(search.value));
  wrap.append(search, control);
  return wrap;
}
