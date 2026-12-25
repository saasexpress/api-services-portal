import { useSearchParams } from 'react-router-dom';
import * as React from 'react';
import { useAuth } from '@/shared/services/auth';
import { useRouter } from '@/navigation';

const AuthCallbackPage = () => {
  const identity = useSearchParams()[0].get('identity');
  const { ok } = useAuth();
  const router = useRouter();

  React.useEffect(() => {
    if (ok) {
      if (identity === 'provider') {
        router.push('/manager/gateways');
      } else {
        router.push('/devportal/api-directory');
      }
    } else {
      router.push('/login');
    }
  }, [ok]);

  return <></>;
};

export default AuthCallbackPage;
