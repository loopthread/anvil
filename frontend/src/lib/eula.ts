// The Minecraft EULA is accepted by the server's operator, never by Anvil.
// The backend refuses to start an instance until an acceptance is recorded or
// eula.txt already says true, so these helpers only drive the UI.

export const EULA_URL = "https://aka.ms/MinecraftEULA";

/** The instant an instance recorded an acceptance, or null when it never did. */
export function eulaAcceptedAt(instance: { EULAAcceptedAt?: string }): Date | null {
  const raw = instance.EULAAcceptedAt;
  if (!raw) return null;
  const d = new Date(raw);
  // Go's zero time arrives as 0001-01-01T00:00:00Z.
  if (isNaN(d.getTime()) || d.getUTCFullYear() <= 1) return null;
  return d;
}

export function eulaAccepted(instance: { EULAAcceptedAt?: string }): boolean {
  return eulaAcceptedAt(instance) !== null;
}
