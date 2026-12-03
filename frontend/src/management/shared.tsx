import type { State } from "../types";

export type Action = <T = unknown>(
  method: string,
  params?: unknown,
) => Promise<T | undefined>;

export interface PageProps {
  state: State;
  action: Action;
  workspaceId: string;
  sessionId: string;
}

export function JsonDetails({ value }: { value: unknown }) {
  return <pre className="json-view">{JSON.stringify(value, null, 2)}</pre>;
}
