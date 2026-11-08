// The gateway a detached window uses (ADR-024).
//
// A detached window is a separate process that owns no session and never opens the vault; every
// backend call has to run in the main process. Its Go side therefore binds one generic method,
// Call(method, args), and this Proxy turns the whole typed AppGateway into calls of it. That is
// what lets the window run the same api/* and actions/* code as the main window without a second
// list of bindings to keep in step with the first.
import type { AppGateway } from './gateway';

/** The one binding a detached window's Go side exposes for backend calls. */
export interface DetachedWindowBridge {
  Call(method: string, args: unknown[]): Promise<unknown>;
}

export function detachedGateway(bridge: DetachedWindowBridge): AppGateway {
  const handler: ProxyHandler<object> = {
    get(_target, prop) {
      // `then` must stay undefined: anything that awaits or Promise.resolve()s the gateway itself
      // would otherwise treat it as a thenable and wait forever on a Call named "then".
      if (typeof prop !== 'string' || prop === 'then') return undefined;
      return (...args: unknown[]) => bridge.Call(prop, args);
    },
  };
  return new Proxy({}, handler) as AppGateway;
}
