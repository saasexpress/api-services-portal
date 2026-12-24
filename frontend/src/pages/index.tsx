import { Link } from 'react-router-dom';
import { FiArrowRight, FiBookOpen, FiServer } from 'react-icons/fi';
import PageTitle from '@/PageTitle';
import { useAuth } from '@/shared/services/auth';
import styles from './home.module.css';

export default function Home() {
  const { user } = useAuth();
  return (
    <>
      <PageTitle>API Program Services | Home</PageTitle>
      <section className={styles.hero}>
        <div>
          <h1>BC Government<br/>API Services Portal</h1>
          <p>Discover, connect to and publish APIs across the Government of British Columbia.</p>
        </div>
      </section>
      <div className={styles.paths}>
        <Link to="/devportal/api-directory">
          <FiBookOpen aria-hidden />
          <h2>For Developers</h2>
          <p>Explore available services, review access requirements and request credentials for your application.</p>
          <span>Visit the Directory <FiArrowRight aria-hidden /></span>
        </Link>
        <Link to={user ? '/manager/gateways' : '/login?identity=provider&f=%2Fmanager%2Fgateways'}>
          <FiServer aria-hidden />
          <h2>For API Providers</h2>
          <p>Manage gateways, publish your ministry’s APIs and decide who can use them.</p>
          <span>{user ? 'Manage gateways' : 'Login as an API provider'} <FiArrowRight aria-hidden /></span>
        </Link>
      </div>
    </>
  );
}
