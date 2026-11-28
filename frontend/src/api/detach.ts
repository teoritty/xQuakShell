// One wrapper per detached-window RPC of the main window (ADR-024). No store access here.
import { callBackend, callBackendVoid } from '../backend/callBackend';
import type { TabSnapshot, TabKind } from '../terminal/tabSnapshot';

export interface DetachRequest {
  tabId: string;
  kind: TabKind;
  title: string;
  snapshot: TabSnapshot;
  x: number;
  y: number;
  width: number;
  height: number;
}

export function prepareDetachTab(tabId: string): Promise<void> {
  return callBackendVoid('Open in separate window', (app) => app.PrepareDetachTab(tabId), { rethrow: true });
}

export function detachTabRpc(req: DetachRequest): Promise<void> {
  // reason: the binding generator types json.RawMessage as number[]; the snapshot is a JSON
  // object, which is exactly what a RawMessage field accepts on the Go side.
  return callBackendVoid('Open in separate window', (app) => app.DetachTab(req as any), { rethrow: true });
}

export function cancelDetachTab(tabId: string): Promise<void> {
  return callBackendVoid('Open in separate window', (app) => app.CancelDetachTab(tabId));
}

export interface DropPoint {
  x: number;
  y: number;
  outside: boolean;
}

export function detachDropPoint(): Promise<DropPoint> {
  return callBackend('Open in separate window', { x: 0, y: 0, outside: false }, (app) => app.DetachDropPoint());
}

export function ackDetachedTabReturned(tabId: string): Promise<void> {
  return callBackend('Return tab', undefined as void, (app) => app.AckDetachedTabReturned(tabId));
}
