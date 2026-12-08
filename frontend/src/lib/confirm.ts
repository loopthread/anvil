import { reactive } from "vue";

export interface ConfirmOptions {
  title: string;
  message?: string;
  detail?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  checkbox?: { label: string; checked: boolean };
}

export interface ConfirmResult {
  ok: boolean;
  checked: boolean;
}

interface ConfirmState extends ConfirmOptions {
  open: boolean;
  checked: boolean;
}

const state = reactive<ConfirmState>({
  open: false,
  title: "",
  checked: false,
});

let resolver: ((r: ConfirmResult) => void) | null = null;
let restoreFocus: HTMLElement | null = null;

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") resolveConfirm(false);
}

/** Promise-based replacement for window.confirm with an optional checkbox. */
export function confirmAction(opts: ConfirmOptions): Promise<ConfirmResult> {
  if (resolver) resolveConfirm(false);
  Object.assign(state, opts, {
    open: true,
    checkbox: opts.checkbox ?? undefined,
    checked: opts.checkbox?.checked ?? false,
  });
  restoreFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  document.addEventListener("keydown", onKey);
  return new Promise<ConfirmResult>((resolve) => {
    resolver = resolve;
  });
}

export function resolveConfirm(ok: boolean): void {
  if (!resolver) return;
  const resolve = resolver;
  resolver = null;
  document.removeEventListener("keydown", onKey);
  const result = { ok, checked: state.checked };
  state.open = false;
  resolve(result);
  restoreFocus?.focus();
  restoreFocus = null;
}

export function useConfirmState() {
  return state;
}
