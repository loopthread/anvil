// Components with unsaved edits can register a guard that navigation code
// awaits before leaving the screen.
export type NavigationGuard = () => boolean | Promise<boolean>;

const guards = new Set<NavigationGuard>();

/** Register a guard; the returned function unregisters it. */
export function registerGuard(guard: NavigationGuard): () => void {
  guards.add(guard);
  return () => guards.delete(guard);
}

/** True when every guard agrees to leave, false when one vetoed. */
export async function canNavigate(): Promise<boolean> {
  for (const guard of [...guards]) {
    if (!(await guard())) return false;
  }
  return true;
}
