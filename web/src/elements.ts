// Rendering of the UI elements that `sherry ui` emits.

import type { UIElement } from "./protocol.ts";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, text?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

// Answer sends the answer of a blocking element to the kernel.
export type Answer = (id: string, value: string) => void;

export function renderElement(element: UIElement, answer?: Answer): HTMLElement {
  switch (element.kind) {
    case "form":
      return renderForm(element);
    case "link": {
      const link = el("a", "ui-link", element.attrs.label || element.attrs.url);
      link.href = element.attrs.url ?? "";
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      return link;
    }
    case "text_input":
      return renderTextInput(element, answer);
    case "html": {
      const frame = el("iframe", "ui-html");
      // No allow-same-origin: the HTML cannot reach the editor or its socket.
      frame.setAttribute("sandbox", "allow-scripts allow-forms allow-popups");
      frame.srcdoc = element.body ?? "";
      return frame;
    }
  }
  return el("div", "ui-error", `unknown ui element ${String((element as UIElement).kind)}`);
}

function renderForm(element: UIElement): HTMLElement {
  const attrs = element.attrs;
  const box = el("div", "ui-form");
  const form = el("form");
  form.method = attrs.action ?? "get";
  form.action = attrs.target ?? "";
  form.target = "_blank";
  form.rel = "noopener noreferrer";

  if (attrs.title) box.append(el("div", "ui-form-title", attrs.title));

  const target = el("div", "ui-form-target", `${(attrs.action ?? "get").toUpperCase()} ${attrs.target ?? ""}`);
  form.append(target);

  for (const field of element.fields ?? []) {
    const label = el("label", "ui-field");
    label.append(el("span", "", field.name));
    const input = el("input");
    input.name = field.name;
    input.value = field.value;
    label.append(input);
    form.append(label);
  }

  const submit = el("button", "btn primary", attrs.submit || "Send");
  submit.type = "submit";
  form.append(submit);
  box.append(form);

  if (attrs.mode === "fetch") {
    const result = el("pre", "ui-form-result");
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      void sendFetch(form, result);
    });
    box.append(result);
  }

  return box;
}

async function sendFetch(form: HTMLFormElement, result: HTMLElement): Promise<void> {
  const data = new FormData(form);
  const method = form.method.toUpperCase();
  let url = form.action;
  const init: RequestInit = { method };
  if (method === "GET") {
    const query = new URLSearchParams();
    for (const [key, value] of data) query.append(key, String(value));
    url += (url.includes("?") ? "&" : "?") + query.toString();
  } else {
    init.body = new URLSearchParams([...data].map(([k, v]) => [k, String(v)]));
  }
  result.textContent = `${method} ${url} ...`;
  try {
    const response = await fetch(url, init);
    const text = await response.text();
    result.textContent = `${response.status} ${response.statusText}\n\n${text}`;
  } catch (error) {
    result.textContent = `request failed: ${String(error)}\nThe target must allow CORS for mode=fetch; mode=tab has no such limit.`;
  }
}

// renderTextInput shows an input that answers once. An element without an
// ID or answer callback has nobody waiting for it and stays read-only.
function renderTextInput(element: UIElement, answer?: Answer): HTMLElement {
  const attrs = element.attrs;
  const form = el("form", "ui-text-input");
  if (element.id) form.dataset.input = element.id;
  const label = el("label", "ui-field");
  if (attrs.label) label.append(el("span", "", attrs.label));
  const input = el("input");
  input.placeholder = attrs.placeholder ?? "";
  input.value = attrs.default ?? "";
  label.append(input);
  const submit = el("button", "btn primary", "OK");
  submit.type = "submit";
  form.append(label, submit);

  const id = element.id;
  if (!id || !answer) {
    markAnswered(form, element.answer);
    return form;
  }
  if (element.answer !== undefined) {
    markAnswered(form, element.answer);
    return form;
  }
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    answer(id, input.value);
    markAnswered(form, input.value);
  });
  return form;
}

// markAnswered locks a text input; value replaces the shown text when set.
export function markAnswered(form: HTMLElement, value?: string): void {
  const input = form.querySelector("input");
  if (input && value !== undefined) input.value = value;
  for (const control of form.querySelectorAll<HTMLInputElement | HTMLButtonElement>("input, button")) control.disabled = true;
  form.classList.add("answered");
}
