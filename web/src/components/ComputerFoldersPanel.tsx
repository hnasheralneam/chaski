import { useCallback, useEffect, useState } from 'react';
import { Alert, Box, Button, ButtonBase, Chip, CircularProgress, Collapse, Drawer, IconButton, Menu, MenuItem, ListItemIcon, ListItemText, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import ComputerIcon from '@mui/icons-material/ComputerOutlined';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import FolderOpenIcon from '@mui/icons-material/FolderOpenOutlined';
import FileIcon from '@mui/icons-material/InsertDriveFileOutlined';
import AddIcon from '@mui/icons-material/CreateNewFolderOutlined';
import AskIcon from '@mui/icons-material/ChatBubbleOutline';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import { api } from '../api';
import { m3Tokens, mono, motion, segmented } from '../theme/m3';
import type { ConnectedDevice, DeviceDirEntry, DeviceFileRead, LocalFolder } from '../types';

export function folderBaseName(path: string): string {
  const cleaned = path.replace(/[\\/]+$/, '');
  const parts = cleaned.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || cleaned || path;
}

function formatBytes(n?: number): string {
  if (!n || n <= 0) return '';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10 * 1024 ? 1 : 0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function sameFolder(a: LocalFolder, b: LocalFolder): boolean {
  return a.client_id === b.client_id && a.path === b.path;
}

interface TreeProps {
  deviceId: string;
  dirPath: string;
  depth: number;
  selectedPath: string;
  onOpenFile: (deviceId: string, path: string) => void;
}

function DirTree({ deviceId, dirPath, depth, selectedPath, onOpenFile }: TreeProps) {
  const [entries, setEntries] = useState<DeviceDirEntry[] | null>(null);
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});

  useEffect(() => {
    let active = true;
    api.listDeviceDir(deviceId, dirPath).then(
      (res) => {
        if (!active) return;
        setEntries(res.entries ?? []);
        setTruncated(Boolean(res.truncated));
        setError('');
      },
      (err) => {
        if (!active) return;
        setError(err instanceof Error ? err.message : 'Could not read folder.');
      },
    );
    return () => { active = false; };
  }, [deviceId, dirPath]);

  if (error) {
    return (
      <Typography variant="caption" color="error" sx={{ display: 'block', pl: 2 + depth * 2, pr: 2, py: 0.75 }}>
        {error}
      </Typography>
    );
  }
  if (!entries) {
    return (
      <Stack direction="row" alignItems="center" spacing={1} sx={{ pl: 2 + depth * 2, py: 0.75 }}>
        <CircularProgress size={14} />
        <Typography variant="caption" color="text.secondary">Loading…</Typography>
      </Stack>
    );
  }
  if (entries.length === 0) {
    return (
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', pl: 2 + depth * 2, py: 0.75 }}>
        Empty folder.
      </Typography>
    );
  }

  return (
    <Box>
      {entries.map((entry) => {
        const isOpen = Boolean(expanded[entry.path]);
        if (entry.is_dir) {
          return (
            <Box key={entry.path}>
              <ButtonBase
                onClick={() => setExpanded((prev) => ({ ...prev, [entry.path]: !prev[entry.path] }))}
                aria-expanded={isOpen}
                sx={{
                  width: '100%',
                  minHeight: 34,
                  pl: 1.25 + depth * 1.75,
                  pr: 1.5,
                  gap: 0.75,
                  justifyContent: 'flex-start',
                  textAlign: 'left',
                  '&:hover': { bgcolor: m3Tokens.surfaceContainerHigh },
                }}
              >
                <ChevronIcon sx={{ fontSize: 16, color: 'text.secondary', transform: isOpen ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
                {isOpen ? <FolderOpenIcon sx={{ fontSize: 16, color: m3Tokens.primary }} /> : <FolderIcon sx={{ fontSize: 16, color: 'text.secondary' }} />}
                <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0, fontSize: 13 }}>{entry.name}</Typography>
              </ButtonBase>
              <Collapse in={isOpen} unmountOnExit>
                <DirTree deviceId={deviceId} dirPath={entry.path} depth={depth + 1} selectedPath={selectedPath} onOpenFile={onOpenFile} />
              </Collapse>
            </Box>
          );
        }
        const selected = selectedPath === entry.path;
        return (
          <ButtonBase
            key={entry.path}
            onClick={() => onOpenFile(deviceId, entry.path)}
            aria-current={selected ? 'true' : undefined}
            sx={{
              width: '100%',
              minHeight: 32,
              pl: 3.5 + depth * 1.75,
              pr: 1.5,
              gap: 0.75,
              justifyContent: 'flex-start',
              textAlign: 'left',
              bgcolor: selected ? m3Tokens.secondaryContainer : 'transparent',
              color: selected ? m3Tokens.onSecondaryContainer : 'inherit',
              '&:hover': { bgcolor: selected ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh },
            }}
          >
            <FileIcon sx={{ fontSize: 15, opacity: 0.75, flexShrink: 0 }} />
            <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0, fontSize: 13, fontFamily: mono }}>{entry.name}</Typography>
            {entry.size !== undefined && entry.size > 0 && (
              <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0, fontVariantNumeric: 'tabular-nums' }}>
                {formatBytes(entry.size)}
              </Typography>
            )}
          </ButtonBase>
        );
      })}
      {truncated && (
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', pl: 2 + depth * 1.75, py: 0.75 }}>
          Showing the first 500 items. Ask the chat to search for specific files.
        </Typography>
      )}
    </Box>
  );
}

interface Props {
  open: boolean;
  folders: LocalFolder[];
  devices: ConnectedDevice[];
  picking: boolean;
  onClose: () => void;
  onPickFolder: (deviceId: string) => void;
  onRemoveFolder: (folder: LocalFolder) => void;
  onAsk: (prompt: string) => void;
}

/** Browse folders opened from the user's actual computer, preview files, and ask about them. */
export function ComputerFoldersPanel({ open, folders, devices, picking, onClose, onPickFolder, onRemoveFolder, onAsk }: Props) {
  const folderDevices = devices.filter((d) => d.folders);
  const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [preview, setPreview] = useState<{ deviceId: string; path: string; data?: DeviceFileRead; error?: string; loading: boolean } | null>(null);

  // Auto-expand when there is a single folder so files are immediately visible.
  useEffect(() => {
    if (!open || folders.length !== 1) return;
    const key = `${folders[0].client_id}:${folders[0].path}`;
    setExpanded((prev) => (key in prev ? prev : { ...prev, [key]: true }));
  }, [open, folders]);

  const openFile = useCallback((deviceId: string, path: string) => {
    setPreview({ deviceId, path, loading: true });
    api.readDeviceFile(deviceId, path, 1, 400).then(
      (data) => setPreview({ deviceId, path, data, loading: false }),
      (err) => setPreview({ deviceId, path, error: err instanceof Error ? err.message : 'Could not read file.', loading: false }),
    );
  }, []);

  const deviceFor = (f: LocalFolder) => devices.find((d) => d.client_id && d.client_id === f.client_id);

  const handleAddClick = (el: HTMLElement) => {
    if (folderDevices.length === 1) {
      onPickFolder(folderDevices[0].id);
      return;
    }
    setMenuAnchor(el);
  };

  return (
    <Drawer
      anchor="right"
      open={open}
      onClose={onClose}
      slotProps={{ paper: { 'aria-label': 'Computer folders', sx: { width: { xs: '100%', sm: 620 }, bgcolor: m3Tokens.surface } } }}
    >
      <Stack direction="row" alignItems="center" spacing={1} sx={{ pl: 3, pr: 1.5, pt: 2, pb: 1, flexShrink: 0 }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="h5">Your computer’s folders</Typography>
          <Typography variant="caption" color="text.secondary">
            Files on your computer — separate from the Chaski server workspace.
          </Typography>
        </Box>
        {folderDevices.length > 0 && (
          <Button
            size="small"
            variant="contained"
            startIcon={picking ? <CircularProgress size={14} color="inherit" /> : <AddIcon />}
            disabled={picking}
            onClick={(e) => handleAddClick(e.currentTarget)}
          >
            Open folder
          </Button>
        )}
        <IconButton aria-label="Close" onClick={onClose}><CloseIcon /></IconButton>
      </Stack>

      <Menu anchorEl={menuAnchor} open={Boolean(menuAnchor)} onClose={() => setMenuAnchor(null)}>
        {folderDevices.map((d) => (
          <MenuItem key={d.id} onClick={() => { setMenuAnchor(null); onPickFolder(d.id); }}>
            <ListItemIcon><ComputerIcon fontSize="small" /></ListItemIcon>
            <ListItemText primary={d.name} />
          </MenuItem>
        ))}
      </Menu>

      <Box sx={{ overflow: 'auto', flex: 1, px: 1.5, pb: 2 }}>
        {folders.length === 0 ? (
          <Stack spacing={1.5} sx={{ px: 2, py: 3 }}>
            <Typography variant="body2" color="text.secondary">
              Open a folder from your computer to browse its files and ask questions about them directly in this chat.
            </Typography>
            {folderDevices.length === 0 && (
              <Alert severity="info" variant="outlined">
                {devices.length > 0
                  ? 'Your connected desktop app needs to be updated to open folders on your computer.'
                  : 'Open Chaski’s desktop app on your computer to pick local folders.'}
              </Alert>
            )}
          </Stack>
        ) : (
          <Box sx={segmented}>
            {folders.map((folder) => {
              const key = `${folder.client_id}:${folder.path}`;
              const dev = deviceFor(folder);
              const isOpen = Boolean(expanded[key]);
              return (
                <Box key={key}>
                  <Stack direction="row" alignItems="center" sx={{ pr: 1 }}>
                    <ButtonBase
                      onClick={() => setExpanded((prev) => ({ ...prev, [key]: !prev[key] }))}
                      aria-expanded={isOpen}
                      sx={{ flex: 1, minWidth: 0, gap: 1, px: 1.5, py: 1, minHeight: 52, justifyContent: 'flex-start', textAlign: 'left' }}
                    >
                      <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: isOpen ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
                      <FolderOpenIcon sx={{ fontSize: 20, color: dev ? m3Tokens.primary : 'text.disabled', flexShrink: 0 }} />
                      <Box sx={{ flex: 1, minWidth: 0 }}>
                        <Stack direction="row" alignItems="center" spacing={1}>
                          <Typography variant="body2" fontWeight={600} noWrap>{folderBaseName(folder.path)}</Typography>
                          {!dev && <Chip size="small" label="Offline" variant="outlined" sx={{ height: 20, fontSize: 11 }} />}
                        </Stack>
                        <Typography variant="caption" color="text.secondary" noWrap component="p" title={folder.path} sx={{ fontFamily: mono }}>
                          {folder.computer_name} · {folder.path}
                        </Typography>
                      </Box>
                    </ButtonBase>
                    <Tooltip title="Ask about this folder">
                      <IconButton size="small" aria-label={`Ask about ${folderBaseName(folder.path)}`} onClick={() => onAsk(`About folder ${folder.path}: `)}>
                        <AskIcon sx={{ fontSize: 18 }} />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title="Remove folder from this chat">
                      <IconButton size="small" aria-label={`Remove ${folderBaseName(folder.path)}`} onClick={() => {
                        if (preview && folders.some((f) => sameFolder(f, folder) && preview.path.startsWith(f.path))) {
                          setPreview(null);
                        }
                        onRemoveFolder(folder);
                      }}>
                        <DeleteIcon sx={{ fontSize: 18 }} />
                      </IconButton>
                    </Tooltip>
                  </Stack>
                  <Collapse in={isOpen} unmountOnExit>
                    <Box sx={{ pb: 1, borderTop: `1px solid ${m3Tokens.outlineVariant}` }}>
                      {dev ? (
                        <DirTree deviceId={dev.id} dirPath={folder.path} depth={0} selectedPath={preview?.path ?? ''} onOpenFile={openFile} />
                      ) : (
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 2, py: 1.5 }}>
                          {folder.computer_name || 'Your computer'} is offline. Open the Chaski desktop app to browse this folder.
                        </Typography>
                      )}
                    </Box>
                  </Collapse>
                </Box>
              );
            })}
          </Box>
        )}

        {preview && (
          <Box sx={{ mt: 2, borderRadius: 4, bgcolor: m3Tokens.surfaceContainer, overflow: 'hidden', border: `1px solid ${m3Tokens.outlineVariant}` }}>
            <Stack direction="row" alignItems="center" spacing={1} sx={{ pl: 2, pr: 1, minHeight: 44, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
              <Typography variant="caption" noWrap title={preview.path} sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontWeight: 600 }}>
                {folderBaseName(preview.path)}
              </Typography>
              <Button size="small" startIcon={<AskIcon sx={{ fontSize: 16 }} />} onClick={() => onAsk(`About ${preview.path}: `)}>
                Ask
              </Button>
              <IconButton size="small" aria-label="Close preview" onClick={() => setPreview(null)}>
                <CloseIcon sx={{ fontSize: 18 }} />
              </IconButton>
            </Stack>
            <Box sx={{ maxHeight: 360, overflow: 'auto', p: 1.5 }}>
              {preview.loading ? (
                <Stack direction="row" spacing={1} alignItems="center" sx={{ p: 1 }}>
                  <CircularProgress size={16} />
                  <Typography variant="body2" color="text.secondary">Reading file…</Typography>
                </Stack>
              ) : preview.error ? (
                <Typography variant="body2" color="error">{preview.error}</Typography>
              ) : preview.data?.binary ? (
                <Typography variant="body2" color="text.secondary">
                  Binary file ({formatBytes(preview.data.size)}). Click Ask to refer to it in chat.
                </Typography>
              ) : (
                <>
                  <Box
                    component="pre"
                    sx={{
                      m: 0,
                      fontFamily: mono,
                      fontSize: 12,
                      lineHeight: 1.5,
                      whiteSpace: 'pre-wrap',
                      overflowWrap: 'anywhere',
                    }}
                  >
                    {preview.data?.text || '(empty file)'}
                  </Box>
                  {preview.data?.truncated && (
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
                      Showing the first lines of {preview.data.total_lines}. Ask the chat to inspect the rest of the file.
                    </Typography>
                  )}
                </>
              )}
            </Box>
          </Box>
        )}
      </Box>
    </Drawer>
  );
}
