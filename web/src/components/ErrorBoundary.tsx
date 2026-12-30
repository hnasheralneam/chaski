import { Component, type ErrorInfo, type ReactNode } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import UpdateIcon from '@mui/icons-material/SystemUpdateAltOutlined';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import { isChunkLoadError, reloadForNewBuild } from '../lib/chunkReload';

interface Props {
  children: ReactNode;
  resetKey?: string;
}

interface State {
  error: Error | null;
}

/** Catches render and lazy-import failures so the page shows a reload prompt instead of going blank. */
export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, _info: ErrorInfo) {
    if (isChunkLoadError(error)) {
      reloadForNewBuild();
    }
  }

  componentDidUpdate(prev: Props) {
    if (this.state.error && prev.resetKey !== this.props.resetKey) {
      this.setState({ error: null });
    }
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    const stale = isChunkLoadError(error);
    const Icon = stale ? UpdateIcon : ErrorOutlineIcon;
    return (
      <Stack role="alert" alignItems="center" justifyContent="center" spacing={1.5} sx={{ flex: 1, minHeight: 240, px: 3, pb: 8, textAlign: 'center' }}>
        <Icon sx={{ fontSize: 44, color: 'text.secondary' }} />
        <Typography variant="h5" component="p">
          {stale ? 'Chaski was updated' : 'This view could not be loaded'}
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 420, overflowWrap: 'anywhere' }}>
          {stale
            ? 'A new version is available, so this page needs to reload to load its latest assets.'
            : error.message || 'An unexpected error occurred.'}
        </Typography>
        <Stack direction="row" spacing={1} sx={{ pt: 1 }}>
          <Button variant="contained" onClick={() => window.location.reload()}>
            Reload
          </Button>
          {!stale && (
            <Button variant="text" onClick={() => this.setState({ error: null })}>
              Try again
            </Button>
          )}
        </Stack>
      </Stack>
    );
  }
}
