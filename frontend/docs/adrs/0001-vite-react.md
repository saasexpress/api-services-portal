# 1. Build the Portal with Vite, TypeScript and React

Accepted on 2026-12-24.

The Go API owns the session and all database access. Use Vite 7 and @vitejs/plugin-react to build a browser application and support hot updates during development. Use TypeScript 7 with a separate no-emit check because Vite strips types without verifying them. Node 22 is a build dependency. Commit package-lock.json and install with npm ci.

Use React and react-dom 18.3 with the createRoot API. This matches the React generation used in [SDX Brochure](https://github.com/bcgov/aps-devops/tree/8e5454104c85b38055b7d0394db06846df29f77c/sdx/brochure-ui) and supports the Portal component set. @types/react, @types/react-dom, @types/node and @types/lodash supply declarations for the compiler. Keep the Portal standalone under frontend. No runtime import resolves into the old Next.js application.

The reference uses Deno and server-rendered pages with React islands. The Portal needs interactive forms, dialogs, client-side filtering and shared query state across most pages. A browser application avoids a second server with access to session headers. It requires JavaScript to display content. Public indexing and no-script rendering are tradeoffs to revisit if those become requirements.
