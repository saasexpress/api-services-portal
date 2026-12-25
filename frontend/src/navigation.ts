import { useLocation, useNavigate, useMatches } from 'react-router-dom';
import { useMemo } from 'react';

export function useRouter() {
  const { pathname, search, hash } = useLocation();
  const navigate = useNavigate();
  const matches = useMatches();
  const route = matches.at(-1)?.id;

  return useMemo(
    () => ({
      pathname: route?.startsWith('/')
        ? route
        : pathname.replace(/\/$/, '') || '/',
      asPath: pathname + search + hash,
      query: Object.fromEntries(new URLSearchParams(search)),
      push: async (to: string) => {
        await navigate(to);
      },
    }),
    [pathname, search, hash, navigate, route]
  );
}
