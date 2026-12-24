import { GraphQLClient } from 'graphql-request';
import {
  QueryKey,
  useInfiniteQuery,
  UseInfiniteQueryOptions,
  UseInfiniteQueryResult,
  useMutation,
  UseMutationOptions,
  UseMutationResult,
  useQuery,
  UseQueryOptions,
  UseQueryResult,
} from 'react-query';
import type { Query } from '@/types/query.types';

// OAuth2 Proxy supplies the signed-in session on same-origin requests.
// Keep the allowlisted documents byte-for-byte intact.
const client = new GraphQLClient('/gql/api', { credentials: 'same-origin' });
async function api<T extends Query>(
  query: string,
  variables: unknown = {}
): Promise<T> {
  try {
    return await client.request<T>(query, variables);
  } catch (error) {
    const errors = error?.response?.errors;
    if (errors?.length) {
      const messages =
        errors[0]?.data?.messages ?? errors.map((e) => e.message);
      throw messages.join('\n');
    }
    throw error;
  }
}

interface UseApiOptions {
  query: string;
  variables?: unknown;
}

export const useApi = (
  key: QueryKey,
  query: UseApiOptions,
  queryOptions: UseQueryOptions = { suspense: true }
): UseQueryResult<Query> => {
  return useQuery<Query>(
    key,
    async () => await api<Query>(query.query, query.variables),
    queryOptions
  );
};

const PER_PAGE = 25;
export const useInfiniteApi = (
  key: QueryKey,
  query: UseApiOptions,
  queryOptions: UseInfiniteQueryOptions = { suspense: true }
): UseInfiniteQueryResult<Query> => {
  return useInfiniteQuery<Query>(
    key,
    async ({ pageParam }) => {
      const skip = pageParam ? pageParam * PER_PAGE : 0;
      const variables = (query.variables as Record<string, string>) ?? {};
      return api<Query>(query.query, { ...variables, skip, first: PER_PAGE });
    },
    {
      ...queryOptions,
      getNextPageParam: (lastPage, pages) => {
        const lastArray = Object.values(lastPage)[0];
        if (Array.isArray(lastArray) && lastArray.length !== PER_PAGE) {
          return undefined;
        }
        return pages.length;
      },
    }
  );
};

export const useApiMutation = <T>(
  mutation: string,
  options = {}
): UseMutationResult => {
  const mutate = useMutation(
    async (variables: T) => await api<Query>(mutation, variables),
    options
  );
  return mutate;
};

export async function restApi<T>(
  url: string,
  options?: RequestInit
): Promise<T> {
  const headers = new Headers(options?.headers);
  if (!headers.has('Accept')) headers.set('Accept', 'application/json');
  const response = await fetch(url, { ...options, headers });
  if (!response.ok) throw await prepareError(response);
  return response.headers.get('Content-Type')?.includes('application/json')
    ? response.json()
    : ((await response.text()) as T);
}

export const useRestApi = <T>(
  key: QueryKey,
  url: string,
  queryOptions: UseQueryOptions<T> = { suspense: true },
  options?: RequestInit
): UseQueryResult<T> => {
  return useQuery<T, Error>(
    key,
    async () => await restApi<T>(url, options),
    queryOptions
  );
};

export const useRestMutationApi = <T>(
  mutationOptions: UseMutationOptions<
    T,
    Error,
    { url: string; options?: RequestInit }
  > = {}
): UseMutationResult<T> => {
  return useMutation(
    async (info: { url: string; options?: RequestInit }) =>
      await restApi<T>(info.url, info.options),
    mutationOptions
  );
};

async function prepareError(response: any) {
  const contentType = response.headers.get('Content-Type');
  if (contentType?.includes('application/json')) {
    const json = await response.json();
    const hasErrors = Boolean(json?.errors) || Boolean(json?.details);
    if (hasErrors) {
      if (json.errors && json.errors[0]?.data?.messages) {
        throw json.errors[0]?.data?.messages.join('\n');
      } else if (json.details) {
        const result = [];
        Object.entries(json.details).forEach(([key, value]) => {
          result.push(`${key}: ${(value as any).message}`);
        });
        throw result.join('\n');
      }
      throw json.errors?.map((e) => e.message).join('\n');
    }
  }
  throw `${response.statusText}`;
}

export default api;
