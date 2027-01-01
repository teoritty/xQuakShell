// Autosave and required plugin fields.
//
// The panel autosaves on every keystroke, and the backend refuses the WHOLE save when a required
// field arrives empty ("validation failed for field "password": field is required"). An empty
// required value left in the payload therefore turned one cleared box into an error on every later
// change - the complaint this test pins down. A required field with no value must not be sent at
// all: absence means "keep what is stored", and the inline validator already shows the user which
// box is still empty.

import type { ConnectionDetailsDraft } from './types';
import { buildConnectionSavePayload } from './savePayload';
import { applyProtocolFieldDefaults } from './connectionFormMode';
import type { ConnectionProtocol } from '../../actions/protocolActions';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error(msg);
}

function rdpDraft(over: Partial<ConnectionDetailsDraft>): ConnectionDetailsDraft {
  return {
    editingId: 'c1',
    name: 'RDP box',
    protocol: 'rdp',
    host: 'host.example.com',
    port: 3389,
    tags: [],
    users: [],
    defaultUserId: '',
    jumpHops: [],
    forwardRules: [],
    pluginFields: {},
    storedSecretFields: [],
    pluginFieldsTouched: {},
    requiredFieldIds: [],
    agentForwarding: null,
    ...over,
  };
}

function pluginFieldsOf(payload: Record<string, unknown>): Record<string, string> {
  return payload.pluginFields as Record<string, string>;
}

// The user cleared a stored password: the vault keeps the old one, the payload says nothing about
// the field, and the other edits still save.
const cleared = buildConnectionSavePayload(
  rdpDraft({
    pluginFields: { username: 'alice', domain: 'work', password: '' },
    storedSecretFields: ['password'],
    pluginFieldsTouched: { password: true, domain: true },
    requiredFieldIds: ['username', 'password'],
  }),
  { folderId: '', order: 0 },
);
const clearedFields = pluginFieldsOf(cleared);
assert(!('password' in clearedFields), 'a cleared required field must not poison the payload');
assert(clearedFields.username === 'alice', 'the other fields still save');
assert(clearedFields.domain === 'work', 'a touched optional field saves');

// Clearing an OPTIONAL secret must still reach the backend as "": that is how a stored optional
// secret gets deleted. The exception is for required fields, not for secrets in general.
const clearedOptional = buildConnectionSavePayload(
  rdpDraft({
    pluginFields: { pin: '' },
    storedSecretFields: ['pin'],
    pluginFieldsTouched: { pin: true },
    requiredFieldIds: [],
  }),
  { folderId: '', order: 0 },
);
assert(pluginFieldsOf(clearedOptional).pin === '', 'an optional cleared secret is sent so the vault drops it');

// The same for required non-secret fields: sending '' is a save the backend is certain to refuse,
// so omitting it keeps the autosave alive for everything else.
const clearedUsername = buildConnectionSavePayload(
  rdpDraft({
    pluginFields: { username: '', password: 'pw' },
    requiredFieldIds: ['username', 'password'],
    pluginFieldsTouched: { username: true },
  }),
  { folderId: '', order: 0 },
);
const clearedUsernameFields = pluginFieldsOf(clearedUsername);
assert(!('username' in clearedUsernameFields), 'a cleared required text field is omitted, not refused');
assert(clearedUsernameFields.password === 'pw', 'the password still saves');

// applyProtocolFieldDefaults is the one place every draft meets the protocol catalog (sync, protocol
// switch, catalog resync), so required ids ride along with the defaults.
const rdpDef: ConnectionProtocol = {
  id: 'rdp',
  label: 'RDP',
  defaultPort: 3389,
  fields: [
    {
      id: 'auth',
      label: 'Authentication',
      order: 1,
      fields: [
        { id: 'username', label: 'Username', type: 'text', order: 1, required: true, secret: false },
        { id: 'domain', label: 'Domain', type: 'text', order: 2, secret: false },
        { id: 'password', label: 'Password', type: 'password', order: 3, required: true, secret: true },
      ],
    },
  ],
} as unknown as ConnectionProtocol;

const filled = rdpDraft({});
applyProtocolFieldDefaults(filled, 'rdp', [rdpDef]);
assert(
  JSON.stringify(filled.requiredFieldIds) === JSON.stringify(['username', 'password']),
  `required ids from the catalog, got ${JSON.stringify(filled.requiredFieldIds)}`,
);

// A protocol the catalog does not know must not carry stale ids from the previous one.
const switched = rdpDraft({ requiredFieldIds: ['username', 'password'] });
applyProtocolFieldDefaults(switched, 'unknown', []);
assert(switched.requiredFieldIds.length === 0, 'no catalog entry means no required ids');

console.log('requiredFieldSave.test.ts: all passed');
