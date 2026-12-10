// Browser transport for the web UI.
//
// The Go server injects window.__ANVIL_WEB__ into index.html. When it is set,
// service calls go over HTTP (POST /api/call) instead of the Wails bindings,
// progress events arrive over server-sent events, and the login page is shown.

import { Clipboard } from "@wailsio/runtime";

declare global {
  interface Window {
    __ANVIL_WEB__?: boolean;
  }
}

export const isWeb = typeof window !== "undefined" && window.__ANVIL_WEB__ === true;

interface CallResponse {
  result?: unknown[];
  error?: string;
}

let unauthorizedHandler: (() => void) | null = null;

/** Register what runs when a call is rejected because the session is gone. */
export function onUnauthorized(handler: () => void): void {
  unauthorizedHandler = handler;
}

/** Report that the server no longer accepts this session (also used by uploads). */
export function notifyUnauthorized(): void {
  unauthorizedHandler?.();
}

async function call(service: string, method: string, args: unknown[]): Promise<unknown[]> {
  const res = await fetch("/api/call", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ service, method, args }),
  });
  let body: CallResponse | null = null;
  try {
    body = (await res.json()) as CallResponse;
  } catch {
    // Non-JSON error page; fall back to the status text below.
  }
  if (res.status === 401) {
    notifyUnauthorized();
    throw new Error(body?.error || "authentication required");
  }
  if (!res.ok) {
    throw new Error(body?.error || res.statusText || `Request failed (${res.status})`);
  }
  return body?.result ?? [];
}

type Service = Record<string, (...args: unknown[]) => Promise<unknown>>;

/** A stand-in for a generated Wails binding module, backed by HTTP calls. */
function service(name: string): Service {
  return new Proxy({} as Service, {
    get(_target, prop) {
      if (typeof prop !== "string") return undefined;
      return async (...args: unknown[]) => {
        const result = await call(name, prop, args);
        // Wails returns the value itself for one result and a tuple for
        // several (e.g. [Runtime, boolean]); mirror that.
        return result.length <= 1 ? result[0] : result;
      };
    },
  });
}

export const webServices: Record<string, any> = {
  InstanceService: service("InstanceService"),
  ConfigService: service("ConfigService"),
  ModpackService: service("ModpackService"),
  BackupService: service("BackupService"),
  JavaService: service("JavaService"),
  ProgressService: service("ProgressService"),
  SettingsService: service("SettingsService"),
  ModsService: service("ModsService"),
  UpdateService: service("UpdateService"),
  FileService: service("FileService"),
};

/** Subscribe to progress events; returns an unsubscribe function. */
export function subscribeProgress(cb: (data: unknown) => void): () => void {
  const source = new EventSource("/api/events");
  const listener = (ev: MessageEvent) => {
    try {
      cb(JSON.parse(ev.data));
    } catch {
      // Ignore malformed events instead of breaking the stream.
    }
  };
  source.addEventListener("progress", listener as EventListener);
  return () => source.close();
}

export async function checkSession(): Promise<boolean> {
  const res = await fetch("/api/session");
  if (!res.ok) return false;
  const body = (await res.json()) as { authenticated?: boolean };
  return body.authenticated === true;
}

export async function login(token: string): Promise<void> {
  const res = await fetch("/api/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token }),
  });
  if (res.ok) return;
  let message = "Invalid token";
  try {
    const body = (await res.json()) as { error?: string };
    if (body.error) message = body.error;
  } catch {
    // Keep the default message.
  }
  throw new Error(message);
}

export async function logout(): Promise<void> {
  await fetch("/api/logout", { method: "POST" });
}

/** Copy text using the browser clipboard, or the Wails API on the desktop. */
export async function copyText(text: string): Promise<void> {
  if (isWeb) {
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch {
        // The clipboard API needs a secure context; fall through.
      }
    }
    const area = document.createElement("textarea");
    area.value = text;
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.select();
    try {
      document.execCommand("copy");
    } finally {
      area.remove();
    }
    return;
  }
  await Clipboard.SetText(text);
}
