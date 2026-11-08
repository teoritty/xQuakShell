// The detached window's own controls (ADR-024): the calls that manage the window itself rather
// than reach the backend. Resolved lazily from the live bridge, injectable for tests, and null in
// every window that is not a detached one.
import { liveDetachedWindow } from './liveGateway';
import type { TabKind, TabSnapshot } from '../terminal/tabSnapshot';

export interface DetachedInit {
  tabId: string;
  kind: TabKind;
  title: string;
  snapshot: TabSnapshot | null;
}

export interface DetachedWindowControls {
  Init(): Promise<DetachedInit>;
  Ready(): Promise<void>;
  ReturnToMain(dropX: number, dropY: number): Promise<void>;
  SendSnapshot(snapshot: TabSnapshot): Promise<void>;
  CloseWindow(): Promise<void>;
}

let controls: DetachedWindowControls | null | undefined;

export function getDetachedControls(): DetachedWindowControls | null {
  if (controls === undefined) controls = (liveDetachedWindow() as DetachedWindowControls | null) ?? null;
  return controls;
}

export function setDetachedControls(c: DetachedWindowControls | null): void {
  controls = c;
}

/** Events the detached window's Go side emits; mirror detachwin's constants. */
export const EVENT_SNAPSHOT_REQUESTED = 'DetachedSnapshotRequested';
export const EVENT_CLOSE_REQUESTED = 'DetachedCloseRequested';
