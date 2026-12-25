# 1. Use one Go server and the standard library HTTP stack

Accepted. The Portal already has a separately buildable Next.js frontend. Run it with Next's own production server. Only page and asset paths reach that process. The API process uses Go's method and path patterns, HTTP clients, reverse proxy, JSON decoder, signal handling, and embedded SQL. The feed listener runs in that same process on an unpublished port. Only enable it on a trusted ingestion network.

A third-party router or an application framework would add another middleware and request lifecycle to maintain. Go's standard library covers the required features. Controllers own wire formats, business services own decisions and workflows, and data services implement PostgreSQL and external I/O. The migration command runs offline.

Use the standard testing and httptest packages. Cypress remains the end-to-end contract. A passing unit test does not establish compatibility with a browser workflow.
