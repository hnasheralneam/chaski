import { Box, IconButton, MenuItem, Stack, TextField, Tooltip, Typography } from '@mui/material';
import UpIcon from '@mui/icons-material/ArrowUpward';
import RemoveIcon from '@mui/icons-material/Close';
import { m3Tokens } from '../theme/m3';

interface Props {
  /** Aliases in the order they are tried. */
  chain: string[];
  /** Every model that can be chosen. */
  models: { alias: string; label: string }[];
  onChange: (chain: string[]) => void;
}

/** Orders the models that take over when a session's own model fails. */
export function FallbackChain({ chain, models, onChange }: Props) {
  const label = (alias: string) => models.find((m) => m.alias === alias)?.label ?? alias;
  const shown = chain.filter((a) => models.some((m) => m.alias === a));
  const unused = models.filter((m) => !shown.includes(m.alias));
  const raise = (i: number) => onChange(shown.map((a, j) => (j === i - 1 ? shown[i] : j === i ? shown[i - 1] : a)));

  return (
    <Box>
      <Typography component="h3" variant="body2" fontWeight={600}>If a model fails</Typography>
      <Typography variant="caption" color="text.secondary">When a session’s model is busy, missing, or failing, these take over for the rest of that run, from the top. Models too small for the conversation are skipped.</Typography>
      {shown.length > 0 && (
        <Stack component="ol" spacing={0.5} sx={{ listStyle: 'none', p: 0, my: 1.5 }}>
          {shown.map((alias, i) => (
            <Stack key={alias} component="li" direction="row" alignItems="center" spacing={1} sx={{ pl: 2, pr: 0.75, minHeight: 44, borderRadius: 4, bgcolor: m3Tokens.surfaceContainer }}>
              <Typography variant="body2" color="text.secondary" sx={{ width: 16, fontVariantNumeric: 'tabular-nums' }}>{i + 1}</Typography>
              <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{label(alias)}</Typography>
              {i > 0 && <Tooltip title="Try earlier"><IconButton size="small" aria-label={`Try ${label(alias)} earlier`} onClick={() => raise(i)}><UpIcon fontSize="small" /></IconButton></Tooltip>}
              <Tooltip title="Remove from the chain"><IconButton size="small" aria-label={`Remove ${label(alias)} from the chain`} onClick={() => onChange(shown.filter((a) => a !== alias))}><RemoveIcon fontSize="small" /></IconButton></Tooltip>
            </Stack>
          ))}
        </Stack>
      )}
      {unused.length > 0 && (
        <TextField select size="small" label="Add a fallback model" value="" onChange={(e) => onChange([...shown, e.target.value])} sx={{ mt: shown.length ? 0 : 1.5, width: { xs: '100%', md: 280 } }}>
          {unused.map((m) => <MenuItem key={m.alias} value={m.alias}>{m.label}</MenuItem>)}
        </TextField>
      )}
    </Box>
  );
}
