import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8085',
        ws: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return;
          // The color maths is its own chunk, loaded only when a theme is generated from a color.
          if (id.includes('/node_modules/@material/material-color-utilities/')) return;
          if (id.includes('/node_modules/react/') || id.includes('/node_modules/react-dom/') || id.includes('/node_modules/scheduler/')) return 'vendor-react';
          if (id.includes('/node_modules/@mui/') || id.includes('/node_modules/@emotion/') || id.includes('/node_modules/@material/') || id.includes('/node_modules/@popperjs/')) return 'vendor-mui';
          if (
            id.includes('/node_modules/react-markdown/') ||
            id.includes('/node_modules/remark-') ||
            id.includes('/node_modules/rehype-') ||
            id.includes('/node_modules/mdast-') ||
            id.includes('/node_modules/hast-') ||
            id.includes('/node_modules/micromark') ||
            id.includes('/node_modules/unist-') ||
            id.includes('/node_modules/unified/') ||
            id.includes('/node_modules/vfile')
          ) {
            return 'vendor-markdown';
          }
        },
      },
    },
  },
});
