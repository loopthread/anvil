import { reactive } from "vue";

export type ToastKind = "info" | "success" | "error";

export interface Toast {
  id: number;
  text: string;
  kind: ToastKind;
}

const state = reactive<{ items: Toast[] }>({ items: [] });
let seq = 0;

export function toast(text: string, kind: ToastKind = "info", timeout = 4200): void {
  const id = ++seq;
  state.items.push({ id, text, kind });
  window.setTimeout(() => dismissToast(id), timeout);
}

export function dismissToast(id: number): void {
  const idx = state.items.findIndex((t) => t.id === id);
  if (idx !== -1) state.items.splice(idx, 1);
}

export function useToasts() {
  return state;
}
