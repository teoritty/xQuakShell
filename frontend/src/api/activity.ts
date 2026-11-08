// Tells the idle lockout the user is active. One RPC, no store access.
import { callBackendVoid } from '../backend/callBackend';

export function reportActivity(): Promise<void> {
  return callBackendVoid('Report activity', (app) => app.ReportActivity());
}
