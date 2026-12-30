import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@fontsource-variable/google-sans-flex/rond.css';
import '@fontsource-variable/google-sans-code/wght.css';
import { App } from './App';
import { AppTheme } from './theme/AppTheme';
import { ErrorBoundary } from './components/ErrorBoundary';
import { reloadForNewBuild } from './lib/chunkReload';

window.addEventListener('vite:preloadError', (event) => {
  if (reloadForNewBuild()) {
    event.preventDefault();
  }
});

if ('serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {});
  });
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AppTheme>
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
    </AppTheme>
  </StrictMode>
);
