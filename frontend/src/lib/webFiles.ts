// Typed helpers for the browser-side file picker. The FileService only exists
// on the web transport, so these are not part of the generated bindings.
import { notifyUnauthorized, webServices } from "./web";

export interface PathEntry {
  name: string;
  path: string;
  dir: boolean;
  size: number;
}

export interface PathListing {
  path: string;
  parent: string;
  entries: PathEntry[];
  roots: string[];
}

/** List a directory on the server ("" starts at the user's home). */
export async function listPath(dir: string): Promise<PathListing> {
  return (await webServices.FileService.ListPath(dir)) as PathListing;
}

/** Upload files from the browser and return their paths on the server. */
export async function uploadFiles(files: FileList | File[]): Promise<string[]> {
  const form = new FormData();
  for (const file of Array.from(files)) form.append("file", file, file.name);
  const res = await fetch("/api/upload", { method: "POST", body: form });
  if (res.status === 401) {
    notifyUnauthorized();
  }
  if (!res.ok) {
    let message = res.statusText || `Upload failed (${res.status})`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // Keep the status text.
    }
    throw new Error(message);
  }
  const body = (await res.json()) as { paths?: string[] };
  return body.paths ?? [];
}
