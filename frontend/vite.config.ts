import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@/types': fileURLToPath(new URL('./src/shared/types', import.meta.url)),
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    proxy: Object.fromEntries(
      ['/admin', '/gql', '/about', '/ds/api', '/gw/api', '/oauth2'].map(
        (path) => [path, process.env.PORTAL_PROXY || 'http://localhost:3000']
      )
    ),
  },
  build: { target: 'es2022' },
});
