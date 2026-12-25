import * as React from 'react';
import ActionsMenu from '@/components/actions-menu';
import ConfirmationDialog from '@/components/confirmation-dialog';
import { useApi, useApiMutation } from '@/shared/services/api';
import {
  Box,
  Container,
  Heading,
  Link,
  Td,
  Tr,
  Wrap,
  WrapItem,
  Tag,
  MenuItem,
  Flex,
  useToast,
} from '@chakra-ui/react';
import formatDistanceToNow from 'date-fns/formatDistanceToNow';
import { QueryKey, useQueryClient } from 'react-query';
import EmptyPane from '@/components/empty-pane';
import Filters, { useFilters } from '@/components/filters';
import { ConsumerSummary, Query } from '@/shared/types/query.types';
import { gql } from 'graphql-request';
import PageTitle from '@/PageTitle';
// import InlineManageLabels from '@/components/inline-manage-labels';
import LinkConsumer from '@/components/link-consumer';
import PageHeader from '@/components/page-header';
import PortalLink from '@/PortalLink';
import SearchInput from '@/components/search-input';
import Table from '@/components/table';
import { uid } from 'react-uid';
import GrantAccessDialog from '@/components/access-request/grant-access-dialog';
import ConsumerFilters from '@/components/consumer-filters';
import AccessRequestsList from '@/components/access-request/access-requests-list';
import { useNamespaceBreadcrumbs } from '@/shared/hooks';


interface FilterState {
  products: Record<string, string>[];
  environments: Record<string, string>[];
  scopes: Record<string, string>[];
  roles: Record<string, string>[];
  mostActive: boolean;
  leastActive: boolean;
  labels: { labelGroup: string; value: string }[];
}

const ConsumersPage = () => {
  const queryKey: QueryKey = 'allConsumers';

  const toast = useToast();
  const breadcrumbs = useNamespaceBreadcrumbs([{ text: 'Consumers' }]);
  const client = useQueryClient();
  const [search, setSearch] = React.useState('');
  const [grantAccess, setGrantAccess] = React.useState(null);
  const {
    state,
    addFilter,
    clearFilters,
    removeFilter,
  } = useFilters<FilterState>(
    {
      products: [],
      environments: [],
      scopes: [],
      roles: [],
      mostActive: false,
      leastActive: false,
      labels: [],
    },
    'consumers'
  );

  const filterKey = React.useMemo(() => JSON.stringify(state), [state]);
  const filter = React.useMemo(() => {
    const result = {};
    Object.keys(state).forEach((k) => {
      if (Array.isArray(state[k])) {
        result[k] = state[k].map((v) => v.value);
      } else {
        result[k] = state[k];
      }
    });
    return result;
  }, [state]);
  const { data, isFetching, isSuccess } = useApi(
    [queryKey, filterKey],
    {
      query,
      variables: { filter },
    },
    { suspense: false }
  );
  const deleteMutate = useApiMutation(deleteMutation, {
    onSuccess() {
      client.invalidateQueries(queryKey);
    },
  });
  const consumers = React.useMemo(() => {
    if (!data?.getFilteredNamespaceConsumers) {
      return [];
    }

    const searchTerm = new RegExp(search, 'i');
    const result = data.getFilteredNamespaceConsumers.map((c) => ({
      ...c,
      // Generated usernames contain random suffixes. Keep registration order by default.
      registrationId: Number(c.id),
    }));

    if (!search) {
      return result;
    }

    return result.filter((d) => {
      const labels = d.labels.map((l) => l.values.join(' ')).join(' ');
      return (
        d.username.search(searchTerm) >= 0 || labels.search(searchTerm) >= 0
      );
    });
  }, [data, search]);
  const totalConsumers = consumers.length ?? 0;

  // Events
  const handleDelete = (id: string) => async () => {
    const successId = 'delete-success';
    const errorId = 'delete-error';

    try {
      await deleteMutate.mutateAsync({ id });
      if (!toast.isActive(successId)) {
        toast({
          id: successId,
          title: 'Consumer deleted',
          status: 'success',
        });
      }
    } catch (err) {
      if (!toast.isActive(errorId)) {
        toast({
          id: errorId,
          title: 'Consumer delete failed',
          description: Array.isArray(err)
            ? err.map((e) => e.message).join(', ')
            : err,
          status: 'error',
        });
      }
    }
  };
  const handleGrant = (d: ConsumerSummary) => () => {
    setGrantAccess(d);
  };
  const handleSearchChange = (value: string) => {
    setSearch(value);
  };
  const handleCloseGrantDialog = () => {
    setGrantAccess(null);
  };

  return (
    <>
      <PageTitle>Consumers</PageTitle>
      <Container maxW="6xl">
        <PageHeader
          title="Consumers"
          breadcrumb={breadcrumbs}
          actions={<LinkConsumer queryKey={queryKey} />}
        />
        {isSuccess && (
          <AccessRequestsList
            labels={data?.allConsumerGroupLabels}
            queryKey={queryKey}
          />
        )}
        <Filters
          data={state as FilterState}
          filterTypeOptions={filterTypeOptions}
          onAddFilter={addFilter}
          onClearFilters={clearFilters}
          onRemoveFilter={removeFilter}
          mb={4}
        >
          <ConsumerFilters
            consumers={consumers}
            labels={data?.allConsumerGroupLabels}
          />
        </Filters>
        <Box bgColor="white" mb={4}>
          <Box
            as="header"
            p={4}
            pl={9}
            display="flex"
            alignItems="center"
            justifyContent="space-between"
          >
            <Heading
              size="sm"
              fontWeight="normal"
              data-testid="consumers-count-text"
            >{`${totalConsumers} Consumer${
              totalConsumers === 1 ? '' : 's'
            }`}</Heading>
            <Box minW="400px">
              <SearchInput
                onChange={handleSearchChange}
                value={search}
                data-testid="consumer-search-input"
              />
            </Box>
          </Box>
          <Table
            sortable
            defaultSortKey="registrationId"
            isUpdating={isFetching}
            columns={[
              { name: 'Name/ID', key: 'username' },
              {
                name: 'Labels',
                key: 'tags',
                sortable: false,
              },
              { name: 'Updated', key: 'lastUpdated' },
            ]}
            data={consumers}
            data-testid="all-consumer-control-tbl"
            emptyView={
              <EmptyPane
                title="Create your first consumer"
                message="Consumers access your API under restrictions you set"
              />
            }
          >
            {(d: ConsumerSummary) => (
              <Tr key={uid(d.id)}>
                <Td width="25%">
                  <PortalLink href={`/manager/consumers/${d.id}`}>
                    <Link color="bc-link" textDecor="underline">
                      {d.username}
                    </Link>
                  </PortalLink>
                </Td>
                <Td width="50%">
                  <Wrap spacing={2.5}>
                    {d.labels.map((t) => (
                      <WrapItem key={uid(t)}>
                        <Tag bgColor="white" variant="outline">
                          {`${t.labelGroup} = ${t.values.join(', ')}`}
                        </Tag>
                      </WrapItem>
                    ))}
                  </Wrap>
                </Td>
                <Td width="25%">
                  <Flex align="center" justify="space-between">
                    {formatDistanceToNow(new Date(d.lastUpdated))} ago
                    <ActionsMenu
                      data-testid={`consumer-${d.id}-menu`}
                      placement="left-start"
                    >
                      <MenuItem
                        color="bc-link"
                        onClick={handleGrant(d)}
                        data-testid="consumer-grant-menuitem"
                      >
                        Grant Access
                      </MenuItem>
                      <ConfirmationDialog
                        destructive
                        body="This action cannot be undone"
                        confirmButtonText="Yes, Delete"
                        title={`Delete ${d.username} Consumer?`}
                        onConfirm={(() => handleDelete(d.id))()}
                      >
                        <MenuItem
                          color="red"
                          data-testid="consumer-delete-menuitem"
                        >
                          Delete Consumer...
                        </MenuItem>
                      </ConfirmationDialog>
                    </ActionsMenu>
                  </Flex>
                </Td>
              </Tr>
            )}
          </Table>
        </Box>
      </Container>
      <GrantAccessDialog
        consumer={grantAccess}
        isOpen={Boolean(grantAccess)}
        onClose={handleCloseGrantDialog}
        queryKey={queryKey}
      />
    </>
  );
};

export default ConsumersPage;

const query = gql`
  query GetConsumers($filter: ConsumerQueryFilterInput) {
    allConsumerGroupLabels

    getFilteredNamespaceConsumers(filter: $filter) {
      id
      consumerType
      username
      labels {
        labelGroup
        values
      }
      lastUpdated
    }
  }
`;

const deleteMutation = gql`
  mutation RevokeAllConsumerAccess($id: ID!) {
    revokeAllConsumerAccess(consumerId: $id)
  }
`;

const filterTypeOptions = [
  { name: 'Products', value: 'products' },
  { name: 'Environment', value: 'environments' },
  { name: 'Labels', value: 'labels' },
  { name: 'Scopes', value: 'scopes' },
  { name: 'Roles', value: 'roles' },
];
