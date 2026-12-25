import { useParams } from 'react-router-dom';
import { Container } from '@chakra-ui/react';
import ReactMarkdown from 'react-markdown';
import PageTitle from '@/PageTitle';
import PageHeader from '@/components/page-header';
import { useRestApi } from '@/shared/services/api';
import type { DocumentationArticle } from '@/shared/types/app.types';
import styles from './docs.module.css';

export default function DocumentPage() {
  const { slug } = useParams();
  const {data, isLoading} = useRestApi<DocumentationArticle>(
    ['documents', slug], '/ds/api/documentation/'+encodeURIComponent(slug), {retry:false, suspense:false}
  );
  if (isLoading) return <Container role="status">Loading…</Container>;
  return <Container maxW="6xl">
    <PageTitle>API Services Portal | Documentation</PageTitle>
    <PageHeader breadcrumb={[{text:'Documentation',href:'/docs'}]} title={data?.title || 'Document unavailable'} />
    <article className={styles['markdown-body']}>
      <ReactMarkdown>{data?.content || ''}</ReactMarkdown>
    </article>
  </Container>;
}
