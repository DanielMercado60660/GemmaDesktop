import { Events } from "@wailsio/runtime";

type NativeWindow = Window & {
  _wails?: { environment?: unknown };
  wails?: { invoke?: unknown };
  __GEMMA_CALL__?: (method: string, payload: string) => Promise<string>;
};

export function subscribeLiveEvents(onSignal: () => void): () => void {
  if (import.meta.env.VITEST || typeof window === "undefined") {
    return () => {};
  }
  const host = window as NativeWindow;
  const native = !!(
    host.__GEMMA_CALL__ ||
    host._wails?.environment ||
    host.wails?.invoke ||
    location.protocol === "wails:"
  );
  if (native) {
    try {
      return Events.On("gemma:live", () => onSignal());
    } catch {
      return () => {};
    }
  }
  if (typeof EventSource === "undefined") {
    return () => {};
  }
  const source = new EventSource("/api/events");
  source.onmessage = () => onSignal();
  return () => source.close();
}
