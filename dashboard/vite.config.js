import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  // Existing deployments (Vercel/Netlify/Docker) set REACT_APP_API_URL. Keep honouring it
  // next to the Vite-style VITE_API_URL so nobody has to rename a hosting setting.
  envPrefix: ['VITE_', 'REACT_APP_'],
  server: { port: 3000 },
  // Same output folder as before, so Dockerfile and hosting settings keep working.
  build: { outDir: 'build' },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: './src/setupTests.js',
  },
});
