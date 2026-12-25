import { createRoot } from 'react-dom/client';
import {
  createBrowserRouter,
  RouterProvider,
  ScrollRestoration,
} from 'react-router-dom';
import type { ComponentType } from 'react';
import App from './App';

const pages = import.meta.glob<{ default: ComponentType }>('./pages/**/*.tsx');
const routes = Object.entries(pages).map(([file, load]) => ({
  id: file.slice('./pages'.length).replace(/(?:\/index)?\.tsx$/, '') || '/',
  path:
    file
      .slice('./pages'.length)
      .replace(/(?:\/index)?\.tsx$/, '')
      .replace(/\[(\w+)\]/g, ':$1') || '/',
  lazy: async () => ({ Component: (await load()).default }),
}));
const router = createBrowserRouter([
  {
    element: (
      <>
        <App />
        <ScrollRestoration />
      </>
    ),
    errorElement: (
      <main role="alert">
        <h1>Unable to display this page</h1>
        <p>
          Reload the page to try again or <a href="/">return home</a>.
        </p>
      </main>
    ),
    children: [...routes, { path: '*', element: <h1>Page not found</h1> }],
  },
]);
createRoot(document.getElementById('root')!).render(
  <RouterProvider router={router} />
);
