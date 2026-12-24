import * as React from 'react';
import {
  Box,
  Button,
  Container,
  Grid,
  GridItem,
  Heading,
  Text,
} from '@chakra-ui/react';
import PageTitle from '@/PageTitle';
import PortalLink from '@/PortalLink';

const LoginPage: React.FC = () => {
  return (
    <>
      <PageTitle>API Program Services | Login</PageTitle>
      <Container maxW="6xl">
        <Box as="header" mt={12} mb={6}>
          <Heading>Logged out </Heading>
        </Box>
        <Grid as="section" mb={7} templateColumns="1fr 1fr" gap={6}>
          <GridItem>
            <Text>You have successfully logged out.</Text>
          </GridItem>
        </Grid>
        <PortalLink href="/login">
          <Button as="a">Log Back In</Button>
        </PortalLink>
      </Container>
    </>
  );
};

export default LoginPage;
