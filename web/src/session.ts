/**
 * Session-expired (401) single point of exit. api.ts notifies; App.tsx registers the
 * handler that returns to the login page. No toast here (callers still format errors).
 */
export type SessionExpiredHandler = () => void;

let handler: SessionExpiredHandler | null = null;

export function setSessionExpiredHandler(next: SessionExpiredHandler | null): () => void {
  handler = next;
  return () => {
    if (handler === next) handler = null;
  };
}

export function notifySessionExpired(): void {
  handler?.();
}
