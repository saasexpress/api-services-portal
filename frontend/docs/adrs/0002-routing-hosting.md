# 2. Use React Router and a static web server

Accepted on 2026-12-24.

Use react-router-dom 7 for browser history, navigation, nested layouts, URL parameters, scroll restoration and route errors. Vite discovers page modules and creates lazy imports. The route ID keeps the bracket syntax used by the Portal’s permission and navigation metadata. Static routes take precedence over dynamic identifiers. Links to Keycloak, sign-in, sign-out, API downloads and external sites remain browser navigations.

Use an unprivileged NGINX Alpine container for static files and the HTML fallback on port 3000 inside Compose. Keep the existing portal-ui service name. The Go server proxies only UI paths. The static server has no OAuth client secret or database credentials. Fingerprinted assets can be cached for one year. HTML is revalidated, and a missing script receives a 404 rather than the HTML fallback. Vite's preview server is intended for development.

A hand-written history implementation would duplicate browser navigation semantics. Server-side rendering would put another application runtime in the request path. Keep the existing Go proxy boundary so API routing and session enforcement stay in one place.
