// Server state through @tanstack/query-core with a small signal adapter (D6).
import {
  environmentManager,
  InfiniteQueryObserver,
  MutationObserver,
  QueryClient,
  QueryObserver,
  type DefaultError,
  type InfiniteData,
  type InfiniteQueryObserverOptions,
  type InfiniteQueryObserverResult,
  type MutationObserverOptions,
  type MutationObserverResult,
  type QueryKey,
  type QueryObserverOptions,
  type QueryObserverResult,
} from "@tanstack/query-core";
import { cleanup, signal, type Accessor } from "nsh";

// query-core treats a runtime without `window` as a server and stops polling
// and refetching (probe: 1 request instead of 4 in 3.5 s). NSH is a client.
environmentManager.setIsServer(() => false);

export function createQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: 1, staleTime: 30_000 } } });
}

/** `queryOptions` as an identity helper that keeps the key and data types together. */
export function queryOptions<TData, TKey extends QueryKey = QueryKey>(
  options: QueryObserverOptions<TData, DefaultError, TData, TData, TKey>,
) {
  return options;
}

/** Subscribes while the calling component or effect lives; the accessor tracks the result. */
export function createQuery<TData, TKey extends QueryKey = QueryKey>(
  client: QueryClient,
  options: QueryObserverOptions<TData, DefaultError, TData, TData, TKey>,
): Accessor<QueryObserverResult<TData>> {
  const observer = new QueryObserver<TData, DefaultError, TData, TData, TKey>(client, options);
  const result = signal(observer.getOptimisticResult(client.defaultQueryOptions(options)), { equals: false });
  cleanup(observer.subscribe((next) => result.set(next)));
  return result;
}

export function createInfiniteQuery<TData, TKey extends QueryKey = QueryKey, TPage = unknown>(
  client: QueryClient,
  options: InfiniteQueryObserverOptions<TData, DefaultError, InfiniteData<TData, TPage>, TKey, TPage>,
): Accessor<InfiniteQueryObserverResult<InfiniteData<TData, TPage>>> {
  const observer = new InfiniteQueryObserver<TData, DefaultError, InfiniteData<TData, TPage>, TKey, TPage>(client, options);
  const result = signal(observer.getCurrentResult(), { equals: false });
  cleanup(observer.subscribe((next) => result.set(next)));
  return result;
}

export function createMutation<TData, TVariables = void>(
  client: QueryClient,
  options: MutationObserverOptions<TData, DefaultError, TVariables>,
) {
  const observer = new MutationObserver<TData, DefaultError, TVariables>(client, options);
  const result = signal<MutationObserverResult<TData, DefaultError, TVariables>>(observer.getCurrentResult(), { equals: false });
  cleanup(observer.subscribe((next) => result.set(next)));
  return { result, mutate: (variables: TVariables) => observer.mutate(variables) };
}
