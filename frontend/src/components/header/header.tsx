import { useEffect, useState, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { IconButton } from '@chakra-ui/react';
import MobileNavIcon from './mobile-nav-icon';
import styles from './header.module.css';

export default function Header({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const location = useLocation();
  useEffect(() => setOpen(false), [location]);

  return (
    <header className={styles.header} data-open={open}>
      <a className={styles.skip} href="#main">Skip to main content</a>
      <Link to="/" className={styles.brand}>
        <img src="/images/bcid-logo-positive.png" alt="Government of British Columbia" />
        <span>API Services Portal</span>
      </Link>
      <div className={styles.tools}>
        {children}
        <IconButton
          aria-label="Toggle Navigation"
          aria-expanded={open}
          aria-controls="portal-navigation"
          display={{ sm: 'none' }}
          onClick={() => setOpen(!open)}
          variant="ghost"
          icon={<MobileNavIcon />}
        />
      </div>
    </header>
  );
}
