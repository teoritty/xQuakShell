import type { AgentForwarding, Connection } from '../../stores/appState';
import type { ConnectionDetailsDraft } from './types';
import type { ConnectionProtocol } from '../../actions/protocolActions';
import { ensureHopUiId } from './hopIds';
import { ensureRuleUiId } from './forwardRuleIds';

export function createDraftFromConnection(
  connection: Connection | null | undefined,
  defaultPort: number,
): ConnectionDetailsDraft {
  return {
    editingId: connection?.id || '',
    name: connection?.name || '',
    protocol: connection?.protocol || 'ssh',
    host: connection?.host || '',
    port: connection?.port || defaultPort,
    tags: [...(connection?.tags || [])],
    users: (connection?.users || []).map((u) => ({ ...u })),
    defaultUserId: connection?.defaultUserId || '',
    jumpHops: (connection?.jumpChain || []).map((h, i) => ensureHopUiId({ ...h }, i)),
    forwardRules: (connection?.forwardRules || []).map((r) => ensureRuleUiId({ ...r })),
    pluginFields: { ...(connection?.pluginFields || {}) },
    storedSecretFields: [...(connection?.storedSecretFields || [])],
    pluginFieldsTouched: {},
    // Filled by applyProtocolFieldDefaults, which every caller runs against the catalog right after
    // building a draft; an empty list is the safe "nothing enforced yet" starting point.
    requiredFieldIds: [],
    agentForwarding: copyAgentForwarding(connection?.agentForwarding),
  };
}

function copyAgentForwarding(af: AgentForwarding | undefined): AgentForwarding | null {
  if (!af) return null;
  return { ...af, identityIds: [...(af.identityIds || [])] };
}

export function resolveDefaultPort(
  protocol: string,
  protocols: ConnectionProtocol[],
  connectionPort?: number,
): number {
  if (connectionPort) return connectionPort;
  return protocols.find((p) => p.id === protocol)?.defaultPort || 22;
}
