import type { ConnectionUser } from '../../stores/appState';
import type { ConnectionDetailsDraft } from './types';
import { filterDraftHops, stripDraftHopIdsForSave } from './hopIds';
import { filterDraftRules, stripDraftRuleIdsForSave } from './forwardRuleIds';

export function filterDraftUsers(users: ConnectionUser[]): ConnectionUser[] {
  let filtered = users.filter(
    (u) =>
      u.username.trim() !== '' ||
      (u.authMethod === 'password' && u.passAuth?.passwordId) ||
      (u.authMethod === 'plugin' && u.pluginAuth?.pluginId && u.pluginAuth?.authMethodId) ||
      (u.keyAuth?.identityIds && u.keyAuth.identityIds.length > 0),
  );
  if (filtered.length === 0 && users.length > 0) {
    filtered = [...users];
  }
  return filtered;
}

export interface ConnectionSaveContext {
  folderId: string;
  order: number;
}

export function buildConnectionSavePayload(
  draft: ConnectionDetailsDraft,
  context: ConnectionSaveContext,
): Record<string, unknown> {
  // Protocol controls how the connection is opened, not which reversible draft fields
  // are retained. SSH users and jump hosts are persisted even when a plugin protocol
  // is selected so autosave cannot destroy credential references during protocol
  // switching. Domain connect validation is responsible for ignoring these fields
  // for non-SSH protocols.
  return {
    id: draft.editingId,
    // No stand-in for an emptied name. "New connection" is what creating one is called
    // (actions/connectionActions.ts names it there), and inventing it here turned "I cleared the
    // field to retype it" into a rename the user never asked for. An empty name is an unfinished
    // edit, and the panel does not autosave one - the same rule the tree's rename already follows.
    name: draft.name.trim(),
    protocol: draft.protocol,
    host: draft.host.trim(),
    port: draft.port,
    folderId: context.folderId,
    tags: [...draft.tags],
    users: filterDraftUsers(draft.users),
    defaultUserId: draft.defaultUserId,
    jumpChain: stripDraftHopIdsForSave(filterDraftHops(draft.jumpHops)),
    forwardRules: stripDraftRuleIdsForSave(filterDraftRules(draft.forwardRules)),
    pluginFields: serializePluginFields(
      draft.pluginFields,
      draft.storedSecretFields,
      draft.pluginFieldsTouched,
      draft.requiredFieldIds,
    ),
    agentForwarding: draft.agentForwarding
      ? { ...draft.agentForwarding, identityIds: [...draft.agentForwarding.identityIds] }
      : undefined,
    order: context.order,
  };
}

function serializePluginFields(
  fields: Record<string, unknown>,
  storedSecretFields: string[] = [],
  touched: Record<string, boolean> = {},
  requiredFieldIds: string[] = [],
): Record<string, string> {
  const stored = new Set(storedSecretFields);
  const required = new Set(requiredFieldIds);
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(fields)) {
    // A secret already stored in the vault arrives with no entry at all, but the draft gains one as
    // soon as anything writes the field's value object. Omitting it keeps SavePluginFields from
    // seeing an empty value and deleting the stored secret — the backend preserves any field absent
    // from the payload. Once the user edits it, it is sent normally (empty then clears it on
    // purpose).
    if (stored.has(key) && !touched[key]) continue;
    if (value === undefined || value === null) continue;
    // A required field that is currently empty can only ever be refused: validateFieldValue rejects
    // the entire save for it, and with autosave on every keystroke that one refused save becomes an
    // error on every keystroke after it. Absence means "keep what is stored"; the inline validator
    // shows the user which box is still empty. Optional empties are sent — clearing them on purpose
    // is a legitimate edit.
    if (required.has(key) && String(value) === '') continue;
    if (typeof value === 'boolean') {
      out[key] = value ? 'true' : 'false';
      continue;
    }
    out[key] = String(value);
  }
  return out;
}
