# 4. Resolve exact Portal GraphQL documents

Accepted for the incremental port. The production Portal accepts only the checked-in GraphQL documents. Package those documents with the Go image. Compare the complete query text before dispatch and bind separately decoded variables to fixed projections. The suffix of a known source filename identifies its resolver internally. This decision avoids a second schema generator and an unrestricted query execution engine. There is no runtime query registration.

This approach requires a reviewed resolver and tests whenever a new query shape ships. A recognized document without a resolver returns HTTP 501. Unknown documents return HTTP 403. A general GraphQL schema, arbitrary selections, introspection and uploads are outside the current implementation. Revisit a schema-aware GraphQL library before opening the endpoint to general clients.
