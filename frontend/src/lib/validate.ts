// Shared validation for the instance creation forms.

/** Returns a readable problem with the port, or "" when it is fine. */
export function validatePort(port: number): string {
  // RCON listens 10 ports above the game port, so the game port must leave
  // room for it (the backend enforces the same 65525 limit).
  if (!Number.isInteger(port) || port < 1 || port > 65525) {
    return "Port must be between 1 and 65525.";
  }
  return "";
}

/** Returns a readable problem with the memory allocation, or "" when it is fine. */
export function validateMemory(memoryMB: number): string {
  if (!Number.isFinite(memoryMB) || memoryMB < 512) {
    return "Allocate at least 512 MB of memory.";
  }
  return "";
}

/** First problem with a server port / memory pair, or "". */
export function validateServerSettings(port: number, memoryMB: number): string {
  return validatePort(port) || validateMemory(memoryMB);
}
