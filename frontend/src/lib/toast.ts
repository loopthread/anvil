import { reactive } from "vue";

export type ToastKind = "info" | "success" | "error";

export interface Toast {
  id: number;
  text: string;
  kind: ToastKind;
}

const state = reactive<{ items: Toast[] }>({ items: [] });
let seq = 0;
const MAX_TOASTS = 5;

export function toast(
  text: string,
  kind: ToastKind = "info",
  timeout = kind === "error" ? 8000 : 4200,
): void {
  const id = ++seq;
  state.items.push({ id, text, kind });
  // Keep the stack from growing past the screen on bursts of errors.
  if (state.items.length > MAX_TOASTS) state.items.splice(0, state.items.length - MAX_TOASTS);
  window.setTimeout(() => dismissToast(id), timeout);
}

export function dismissToast(id: number): void {
  const idx = state.items.findIndex((t) => t.id === id);
  if (idx !== -1) state.items.splice(idx, 1);
}

export function useToasts() {
  return state;
}
