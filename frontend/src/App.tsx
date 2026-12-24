import * as React from 'react';
import {
  Box,
  ChakraProvider,
  Toast,
  type ToastProps,
  Container,
  List,
  ListItem,
  Link,
} from '@chakra-ui/react';

import PortalLink from '@/PortalLink';
import { useRouter } from '@/navigation';
import { QueryClient, QueryClientProvider } from 'react-query';
import { AuthProvider } from '@/shared/services/auth/auth-context';
import Global from '@/shared/services/global';
import Header from '@/components/header';
import NavBar from '@/components/nav-bar';
import MaintenanceBanner from '@/components/maintenance-banner';
import theme from '@/shared/theme';
import links, { gatewayPages } from '@/shared/data/links';
import AuthAction from '@/components/auth-action';
import '@bcgov/bc-sans/css/BC_Sans.css';
import '@/shared/styles/global.css';

import { Outlet } from 'react-router-dom';

import CompleteProfile from '@/components/complete-profile';

const footerItems = [
  { href: 'https://www2.gov.bc.ca/gov/content/home', text: 'Home' },
  {
    href: '/content/about-us',
    text: 'About',
  },
  { href: '/content/privacy', text: 'Privacy' },
  {
    href: '/content/accessibility',
    text: 'Accessibility',
  },
  {
    href: '/content/copyright',
    text: 'Copyright',
  },
  {
    href: '/content/contact',
    text: 'Contact Us',
  },
];
// Preserve the Portal's alert semantics for transient operation results.
function OperationAlert(props: ToastProps) {
  return (
    <div role="alert">
      <Toast {...props} />
    </div>
  );
}
const toastOptions = { defaultOptions: { render: OperationAlert } };

const App = () => {
  const router = useRouter();
  const queryClientRef = React.useRef<QueryClient>();
  const site: string = React.useMemo(() => {
    if (router?.pathname.startsWith('/platform')) {
      return 'platform';
    }
    if (router?.pathname.startsWith('/redirect')) {
      return 'redirect';
    }

    return 'devportal';
  }, [router]);

  const requiresNamespace = gatewayPages.includes(router?.pathname);

  if (!queryClientRef.current) {
    queryClientRef.current = new QueryClient({
      defaultOptions: {
        queries: {
          refetchOnWindowFocus: false,
        },
      },
    });
  }

  return (
    <QueryClientProvider client={queryClientRef.current}>
      <ChakraProvider theme={theme} toastOptions={toastOptions}>
        <AuthProvider>
          <Global>
            <CompleteProfile />
            <MaintenanceBanner />
            <Header>
              <AuthAction site={site} />
            </Header>
            <NavBar links={links} site={site} pathname={router?.pathname} />
            <Box
              as="main"
              id="main"
              tabIndex={-1}
              flex={1}
              mt={{
                base: requiresNamespace ? '113px' : '65px',
                sm: requiresNamespace ? '163px' : '115px',
              }}
            >
              <React.Suspense
                fallback={<Container role="status">Loading…</Container>}
              >
                <Outlet />
              </React.Suspense>
            </Box>
            <Box
              as="footer"
              mt={10}
              bgColor="bc-blue"
              borderTop="2px solid"
              borderColor="bc-yellow"
              color="white"
            >
              <Container
                display="flex"
                justifyContent="space-between"
                textAlign="center"
                height={{ base: 'auto', md: '46px' }}
                my={{ base: 4, md: 'none' }}
                maxW="6xl"
              >
                <List
                  display="flex"
                  flexDirection={{ base: 'column', md: 'row' }}
                  flexWrap={{ base: 'nowrap', md: 'wrap' }}
                  color="#fff"
                  sx={{ '& li:last-child a': { border: 'none' } }}
                >
                  {footerItems.map((f) => (
                    <ListItem key={f.text}>
                      <PortalLink href={f.href}>
                        <Link
                          fontSize="xs"
                          borderRight={{
                            base: 'none',
                            md: '1px solid #4b5e7e',
                          }}
                          px="5px"
                          py={{ base: '5px', md: 0 }}
                        >
                          {f.text}
                        </Link>
                      </PortalLink>
                    </ListItem>
                  ))}
                </List>
              </Container>
            </Box>
          </Global>
        </AuthProvider>
      </ChakraProvider>
    </QueryClientProvider>
  );
};

export default App;
