import { Children, useEffect, type ReactNode } from 'react';
export default function PageTitle({ children }: { children: ReactNode }) {
  const title = Children.toArray(children).join('');
  useEffect(() => { document.title = title; }, [title]);
  return null;
}
