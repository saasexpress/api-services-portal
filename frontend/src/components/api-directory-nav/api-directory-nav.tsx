import * as React from 'react';
import PortalLink from '@/PortalLink';
import { Tab, Tabs, TabList } from '@chakra-ui/react';
import { useAuth } from '@/shared/services/auth';
import { useRouter } from '@/navigation';

const ApiDirectoryNav: React.FC = () => {
  const { user } = useAuth();
  const router = useRouter();
  const index = React.useMemo(() => {
    if (router?.pathname.includes('/your-products')) {
      return 1;
    }
    return 0;
  }, [router?.pathname]);

  if (!user || !user?.namespace) {
    return null;
  }

  return (
    <Tabs mt={10} index={index}>
      <TabList borderBottom="none">
        <PortalLink href="/devportal/api-directory">
          <Tab as="a">API Directory</Tab>
        </PortalLink>
        <PortalLink href="/devportal/api-directory/your-products">
          <Tab as="a">Your Products</Tab>
        </PortalLink>
      </TabList>
    </Tabs>
  );
};

export default ApiDirectoryNav;
