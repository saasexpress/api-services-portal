import * as React from 'react';
import {
  Button,
  Menu,
  MenuButton,
  MenuList,
  MenuItem,
  useToast,
} from '@chakra-ui/react';
import { FaPlusCircle } from 'react-icons/fa';
import { QueryKey, useQueryClient } from 'react-query';
import { useApiMutation } from '@/shared/services/api';
import kebabCase from 'lodash/kebabCase';
import { gql } from 'graphql-request';

const options: { name: string; value: string }[] = [
  { name: 'Development', value: 'dev' },
  { name: 'Sandbox', value: 'sandbox' },
  { name: 'Test', value: 'test' },
  { name: 'Production', value: 'prod' },
  { name: 'Other', value: 'other' },
];

interface AddEnvironmentProps {
  environments: string[];
  productId: string;
  productName: string;
  productQueryKey: QueryKey;
}

const AddEnvironment: React.FC<AddEnvironmentProps> = ({
  environments,
  productId,
  productName,
  productQueryKey,
}) => {
  const toast = useToast();
  const client = useQueryClient();
  const mutate = useApiMutation<{ product: string; name: string }>(mutation);
  const availableOptions = options.filter(
    (e) => !environments.includes(e.value)
  );

  const onSelect = (value: string) => async () => {
    try {
      await mutate.mutateAsync({ product: productId, name: value });
      await client.invalidateQueries(productQueryKey);
      toast({
        title: 'Environment added',
        description: 'You may now configure it. By default it is not enabled.',
        status: 'success',
        isClosable: true,
      });
    } catch {
      toast({
        title: 'Action failed',
        description: 'Environment could not be added',
        status: 'error',
        isClosable: true,
      });
    }
  };

  return (
    <Menu isLazy>
      <MenuButton
        as={Button}
        isDisabled={availableOptions.length === 0}
        title={
          availableOptions.length === 0
            ? 'Available environments limit reached'
            : 'Add environment'
        }
        leftIcon={<FaPlusCircle />}
        variant="ghost"
        data-testid={`${kebabCase(productName)}-add-env-btn`}
      >
        Add Env
      </MenuButton>
      <MenuList motionProps={{ transition: { duration: 0 } }}>
        {availableOptions.map((e) => (
          <MenuItem
            key={e.value}
            onClick={onSelect(e.value)}
            value={e.value}
            data-testid={`${kebabCase(productName)}-prd-env-item-${e.value}`}
          >
            {e.name}
          </MenuItem>
        ))}
      </MenuList>
    </Menu>
  );
};

export default AddEnvironment;

const mutation = gql`
  mutation AddEnvironment($name: String!, $product: ID!) {
    createEnvironment(
      data: { name: $name, product: { connect: { id: $product } } }
    ) {
      id
      name
    }
  }
`;
