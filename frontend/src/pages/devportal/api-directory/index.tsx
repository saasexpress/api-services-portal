import * as React from 'react';
import ApiDirectoryNav from '@/components/api-directory-nav';
import { Box, Container, Flex, Input, Select, Text } from '@chakra-ui/react';
// import EmptyPane from '@/components/empty-pane';
import PageTitle from '@/PageTitle';
import PageHeader from '@/components/page-header';
import { restApi } from '@/shared/services/api';
import { useQuery } from 'react-query';
import { Dataset, Product } from '@/shared/types/query.types';
import PreviewBanner from '@/components/preview-banner';
import DiscoveryList from '@/components/discovery-list';

interface DiscoveryDataset extends Dataset {
  products: Product[];
}
const queryKey = ['allProducts', 'discovery'];

const ApiDiscoveryPage = () => {

  const { data } = useQuery(queryKey, () =>
    restApi<DiscoveryDataset[]>('/ds/api/directory')
  );

  return (
    <>
      <PageTitle>API Services Portal | API Directory</PageTitle>
      <PreviewBanner />
      <Container maxW="6xl">
        <ApiDirectoryNav />
        <PageHeader title="API Directory">
          <Text>Find an API and request an API key to get started</Text>
        </PageHeader>
        <Box my={8}>
          {false && (
            <Flex p={4} mb={4} bgColor="white" justify="space-between">
              <Flex align="center">
                <Text as="strong" mr={4}>
                  Filter
                </Text>
                <Select defaultValue="name" variant="bc-input">
                  <option value="name">Name</option>
                  <option value="name">Published Date</option>
                </Select>
              </Flex>
              <Box>
                <Input placeholder="Search APIs" variant="bc-input" />
              </Box>
            </Flex>
          )}
          <DiscoveryList data={data} />
        </Box>
      </Container>
    </>
  );
};

export default ApiDiscoveryPage;
