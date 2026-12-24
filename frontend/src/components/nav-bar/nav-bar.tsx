import * as React from 'react';
import { Box, Container, Flex, Link, Text } from '@chakra-ui/react';
import PortalLink from '@/PortalLink';
import type { NavLink } from '@/shared/data/links';
import NamespaceMenu from '../namespace-menu';
import { useAuth } from '@/shared/services/auth';
import { gatewayPages } from '@/shared/data/links';

const linkProps = {
  px: 4,
  py: "13px",
  display: 'flex',
  alignItems: 'center',
  justifyContent: 'center',
  borderBottomWidth: 2,
  borderBottomColor: 'transparent',
  fontWeight: 400,
  _activeLink: {
    fontWeight: 600,
    backgroundColor: '#f2f6fa',
    borderColor: 'bc-yellow',
  },
  _hover: { textDecoration: 'underline' },
};

interface NavBarProps {
  site: string;
  links: NavLink[];
  pathname: string | undefined;
}

const NavBar: React.FC<NavBarProps> = ({ site, links, pathname }) => {
  const { user } = useAuth();
  const authenticatedLinks = links
    .filter((link) => link.sites.includes(site))
    .filter((link) => link.url)
    .filter(
      (link) =>
        link.access.length === 0 ||
        user?.roles.some((role) => link.access.includes(role))
    );
  const active = React.useMemo(() => {
    if (pathname) {
      return pathname;
    }

    return '';
  }, [pathname]);

  const requiresNamespace = gatewayPages.includes(pathname);

  return (
    <Flex>
      <Box
        as="nav"
        aria-label="Main navigation" id="portal-navigation"
        bg="white" borderBottom="1px solid #d8dce1"
        pos="fixed"
        w="100%"
        zIndex={{ base: 1000, sm: 5 }}
        top="65px"
      >
        <Container
          as="ul"
          maxW="6xl" mx="auto"
          px={{ base: 0, sm: 4 }}
          display="flex"
          alignItems="center"
          flexDir={{ base: 'column', sm: 'row' }}
          color="bc-blue" fontSize="sm"
        >
          {authenticatedLinks.map(({ BadgeElement, ...link }) => (
            <Box
              as="li"
              key={link.url}
              width={{ base: '100%', sm: 'auto' }}
              pos="relative"
              sx={{ listStyle: 'none' }}
            >
              <PortalLink href={link.url}>
                <Link
                  {...linkProps}
                  aria-current={
                    link.url === active || link.altUrls?.includes(active)
                      ? 'page'
                      : false
                  }
                  data-testid={`navbar-link-${link.name}`}
                >
                  <Box as="span" whiteSpace="nowrap" pr={BadgeElement ? 4 : 0}>
                    {link.name}
                  </Box>
                  {BadgeElement && (
                    <Box as="span" display="flex" alignItems="center">
                      <BadgeElement />
                    </Box>
                  )}
                </Link>
              </PortalLink>
            </Box>
          ))}
        </Container>
      </Box>
      {requiresNamespace && (
        <Box
          as="nav"
          aria-label="Selected gateway"
          bg="#e6edf5"
          pos="fixed"
          w="100%"
          zIndex={5}
          top={{ sm: '115px', base: '65px' }}
        >
          <Container maxW="6xl" mx="auto" px={{ base: 0, sm: 4 }}>
            <Flex alignItems="center" h={12} gridGap={2}>
              <Text fontWeight="bold">Gateway selected:</Text>
              <NamespaceMenu user={user} />
            </Flex>
          </Container>
        </Box>
      )}
    </Flex>
  );
};

export default NavBar;
