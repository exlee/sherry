// Input widgets declared by "# @type NAME" lines.

import type { Widget } from "./protocol.ts";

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
      const label = document.createElement("label");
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
        for (const node of [control, ...control.querySelectorAll("input, select, textarea")]) {
          if (node.matches("input, select, textarea")) node.setAttribute("disabled", "");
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
      case "select": {
        const select = document.createElement("select");
        if (value === undefined) {
          const placeholder = document.createElement("option");
          placeholder.value = "";
          placeholder.disabled = true;
          placeholder.textContent = widget.attrs.placeholder || "choose…";
          select.append(placeholder);
        }
        for (const option of (widget.attrs.options ?? "").split(",")) {
          const node = document.createElement("option");
          node.value = node.textContent = option;
          select.append(node);
        }
        select.value = value ?? "";
        select.addEventListener("change", () => send(select.value));
        bind((v) => (select.value = v));
        return select;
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
