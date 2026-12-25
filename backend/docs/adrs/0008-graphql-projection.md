# 8. Project historical GraphQL responses with gqlparser

Accepted. The Portal keeps older documents that select different subsets of the same underlying objects. Use github.com/vektah/gqlparser/v2 v2.5.30 to parse selections and aliases after exact allowlist matching and operation validation. Project only the selected fields from an authorized resolver result. The parser never builds SQL or grants permission to execute a document.

A handwritten tokenizer would need to distinguish fields from argument names and input objects. A general GraphQL execution server would introduce a second routing and authorization layer. The historical resolver handles simple fields and arrays. Documents with fragments or directives require a separate review before registration.
