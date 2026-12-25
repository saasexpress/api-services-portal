import * as React from 'react';

import SyntaxHighlighter from "react-syntax-highlighter/dist/esm/prism-light";
import yaml from "react-syntax-highlighter/dist/esm/languages/prism/yaml";
SyntaxHighlighter.registerLanguage("yaml", yaml);




interface YamlViewerProps {
  doc: string;
}

const YamlViewer: React.FC<YamlViewerProps> = ({ doc }) => {
  return (
    <SyntaxHighlighter language="yaml" bg={'white'}>
      {doc}
    </SyntaxHighlighter>
  );
};

export default YamlViewer;
