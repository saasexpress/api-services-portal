import { Container, Heading, Text, Stack } from '@chakra-ui/react';
import { Link } from 'react-router-dom';
import PageTitle from '@/PageTitle';
import { useRestApi } from '@/shared/services/api';
import type { DocumentationArticle } from '@/shared/types/app.types';

export default function Docs() {
  const { data } = useRestApi<DocumentationArticle[]>('allDocuments', '/ds/api/documentation');
  return <Container maxW="6xl" py={8}>
    <PageTitle>API Services Portal | Documentation</PageTitle>
    <Heading as="h1" size="lg">API guides and documentation</Heading>
    <Stack spacing={5} mt={6}>
      {!data?.length && <Text>No documents are available.</Text>}
      {data?.map(article => <article key={article.slug}>
        <Heading size="md" color="bc-link"><Link to={'/docs/'+encodeURIComponent(article.slug)}>{article.title}</Link></Heading>
        <Text>{article.description}</Text>
      </article>)}
    </Stack>
  </Container>;
}
