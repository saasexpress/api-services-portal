import * as React from 'react';
import {
  Alert,
  AlertTitle,
  Box,
  Center,
  Container,
  Grid,
  Heading,
  Icon,
  Link,
  Spinner,
  Text,
} from '@chakra-ui/react';
import { GiCapitol } from 'react-icons/gi';
import PageTitle from '@/PageTitle';
import PortalLink from '@/PortalLink';
import LoginButtons from '@/components/login-buttons';
import { useAuth } from '@/shared/services/auth';
import { useRouter } from '@/navigation';
import { useGlobal } from '@/shared/services/global';
import { FaCode } from 'react-icons/fa';
import { restApi } from '@/shared/services/api';

const LoginPage = () => {
  const data = useGlobal();
  const { ok, isLoading } = useAuth();
  const router = useRouter();
  const isProvider = router.query.identity === 'provider';
  const iconEl = isProvider ? GiCapitol : FaCode;
  const headerText = isProvider ? 'API Providers' : 'Developers';
  const selectedIdentities = isProvider
    ? data.identities.provider
    : data.identities.developer;

  React.useEffect(() => {
    if (ok) {
      router.push(isProvider ? '/manager/gateways' : '/devportal/api-directory');
    }
  }, [ok]);

  return (
    <>
      <PageTitle>API Program Services | Login</PageTitle>
      <Container maxW="2xl">
        {isLoading && (
          <Center mt={12}>
            <Alert status="info" variant="outline" borderRadius="4">
              <Spinner mr={10} color="bc-blue" />
              <AlertTitle>Authenticating...</AlertTitle>
            </Alert>
          </Center>
        )}
        {!isLoading && (
          <>
            <Box as="header" mt={12} mb={6}>
              <Heading display="flex" alignItems="center" gridGap={4}>
                <Icon as={iconEl} color="bc-blue" />
                {`Login for ${headerText}`}
              </Heading>
            </Box>
            <Box mb={8}>
              <Text>
                {isProvider ? (
                  'Start building and sharing APIs from your Ministry.'
                ) : (
                  <>
                    Visit the{' '}
                    <PortalLink href="/devportal/api-directory">
                      <Link color="bc-link" fontWeight="bold">
                        Directory
                      </Link>
                    </PortalLink>{' '}
                    to see what APIs are available for integration or log in
                    using one of the options available below.
                  </>
                )}
              </Text>
            </Box>
            <Grid gap={8}>
              <LoginButtons
                identities={selectedIdentities}
                identityContent={data.identityContent as Record<string, any>}
              />
            </Grid>
          </>
        )}
      </Container>
    </>
  );
};

export default LoginPage;
