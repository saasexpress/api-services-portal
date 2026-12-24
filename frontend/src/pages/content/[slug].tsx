import { useParams } from 'react-router-dom';
import { Box, Container } from '@chakra-ui/react';
import PageTitle from '@/PageTitle';
import ReactMarkdown from 'react-markdown';

import styles from './content.module.css';

const ContentPage = () => {
  const { slug } = useParams();
  const files = import.meta.glob<string>('../_content/*.md', { eager: true, query: '?raw', import: 'default' });
  const year = new Intl.DateTimeFormat('en-CA', { timeZone:'America/Vancouver',year:'numeric'}).format(new Date());
  const content = files['../_content/' + slug + '.md']?.replaceAll('{{YEAR}}', year);
  if (!content) {
    return <Container><h1>Page not found</h1></Container>;
  }

  return (
    <>
      <PageTitle>API Program Services | Content</PageTitle>
      <Container maxW="6xl">
        <Box my={8} className={styles.content}>
          <ReactMarkdown children={content} />
        </Box>
      </Container>
    </>
  );
};

export default ContentPage;
