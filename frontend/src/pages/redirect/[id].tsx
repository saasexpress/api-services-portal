import { useSearchParams, useParams } from 'react-router-dom';
import * as React from 'react';
import {
  Container,
  Alert,
  AlertIcon,
  AlertTitle,
  AlertDescription,
  Button,
} from '@chakra-ui/react';
import PageTitle from '@/PageTitle';
import PortalLink from '@/PortalLink';
import { Icon } from '@chakra-ui/react';
import { FaArrowCircleRight } from 'react-icons/fa';

const RedirectPage = () => {
  const { id } = useParams();
  const url = useSearchParams()[0].get('url') ?? '';
  const sources = {
    kq: {
      title: 'API Key Request (KQ) has moved',
      description:
        "The KQ application has been replaced with the API Services Portal.  To get a key to an API now, go to the <a href='/devportal/api-directory'>Directory</a> page and request access.",
      moreDetails: '/docs/platform-api-services-portal-released',
    },
    argg: {
      title: 'API Registration Generator (ARGG) has moved',
      description:
        "The ARGG application has been replaced with the API Services Portal.  To get started, go to the <a href='/docs/platform-api-owner-user-journey'>API Owner User Journey</a> guide.",
      moreDetails: '/docs/platform-api-services-portal-released',
    },
    'gwa-ui': {
      title: 'API Services Portal has been upgraded',
      description: "Go to the <a href='/'>API Services Portal</a>",
      moreDetails: '/docs/platform-api-services-portal-released',
    },
    oaseditor: {
      title: 'API Spec Editor has moved',
      description: `The API Spec Editor application has been replaced with an API Swagger Console.  <a href='https://openapi.apps.gov.bc.ca/?url=${encodeURIComponent(url)}' target='_blank'>Open the API Swagger Console</a>.`,
      moreDetails: '/docs/platform-api-services-portal-released',
    },
  };
  return (
    <>
      <PageTitle>API Services Portal | Redirect</PageTitle>
      {sources[id] && (
        <Container maxW="12xl" fontSize="lg" p={0}>
          <Alert
            variant="subtle"
            status="info"
            flexDirection="column"
            alignItems="center"
            justifyContent="center"
            textAlign="center"
            minHeight="300px"
          >
            <AlertIcon boxSize="60px" mr={0} />
            <AlertTitle pb={3} pt={3}>
              {sources[id].title}
            </AlertTitle>
            <AlertDescription
              maxWidth="lg"
              pb={5}
              dangerouslySetInnerHTML={{ __html: sources[id].description }}
              sx={{
                '& a': {
                  textDecoration: 'underline',
                  color: 'bc-link',
                  '&:hover': {
                    textDecoration: 'none',
                  },
                },
              }}
            ></AlertDescription>
            {sources[id].moreDetails && (
              <PortalLink href={sources[id].moreDetails}>
                <Button
                  as="a"
                  fontWeight="bold"
                  rightIcon={<Icon as={FaArrowCircleRight} />}
                  textDecoration="underline"
                  variant="link"
                  color="bc-link"
                  sx={{
                    _hover: {
                      textDecoration: 'none',
                    },
                  }}
                >{`View the release notes`}</Button>
              </PortalLink>
            )}
          </Alert>
        </Container>
      )}
    </>
  );
};

export default RedirectPage;
