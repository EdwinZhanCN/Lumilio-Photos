// The typed Server client (contract 2): openapi-fetch over the generated
// schema, with every request going through the session.
import createClient from "openapi-fetch";
import type { paths } from "./schema";
import type { Session } from "./session";

export function createApiClient(session: Session) {
  return createClient<paths>({ baseUrl: session.origin, fetch: (request: Request) => session.fetch(request) });
}

export type ApiClient = ReturnType<typeof createApiClient>;
