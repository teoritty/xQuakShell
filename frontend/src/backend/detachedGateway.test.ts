import { detachedGateway, type DetachedWindowBridge } from './detachedGateway';

function assert(cond: unknown, msg: string): void {
  if (!cond) throw new Error(msg);
}

function fakeBridge(reply: (method: string, args: unknown[]) => Promise<unknown>) {
  const calls: { method: string; args: unknown[] }[] = [];
  const bridge: DetachedWindowBridge = {
    Call: (method, args) => {
      calls.push({ method, args });
      return reply(method, args);
    },
  };
  return { bridge, calls };
}

async function main(): Promise<void> {
  {
    const { bridge, calls } = fakeBridge(async () => [{ id: 'f1' }]);
    const gw = detachedGateway(bridge);
    const folders = await gw.GetFolders();
    assert(calls.length === 1 && calls[0].method === 'GetFolders', 'a gateway method becomes a Call of the same name');
    assert(Array.isArray(calls[0].args) && calls[0].args.length === 0, 'a niladic method sends an empty argument list');
    assert(Array.isArray(folders) && (folders as { id: string }[])[0].id === 'f1', 'the result comes back as returned');
  }
  {
    const { bridge, calls } = fakeBridge(async () => null);
    const gw = detachedGateway(bridge);
    await gw.SendTerminalInput('s1', 'ls\r', 'ls');
    assert(
      JSON.stringify(calls[0].args) === JSON.stringify(['s1', 'ls\r', 'ls']),
      'arguments travel in order and unchanged',
    );
  }
  {
    const { bridge } = fakeBridge(async () => {
      throw new Error('session not found');
    });
    const gw = detachedGateway(bridge);
    let caught = '';
    try {
      await gw.CloseSession('s1');
    } catch (e) {
      caught = (e as Error).message;
    }
    assert(caught === 'session not found', 'a backend error rejects with the same message the main window would see');
  }
  {
    const { bridge } = fakeBridge(async () => null);
    const gw = detachedGateway(bridge) as unknown as Record<string, unknown>;
    assert(gw['then'] === undefined, 'the proxy must not look like a promise, or awaiting the gateway would hang');
  }
  console.log('detachedGateway: all tests passed');
}

void main().catch((e) => {
  console.error(e);
  process.exit(1);
});
