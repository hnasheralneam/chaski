import { Box, IconButton, Tooltip } from '@mui/material';
import UpIcon from '@mui/icons-material/ArrowUpward';
import RemoveIcon from '@mui/icons-material/Close';
import { m3Tokens, segmented } from '../theme/m3';
import { Pick, SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon } from './Shapes';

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
    <SettingGroup label="If a model fails" hint="When a session’s model is busy, missing, or failing, these take over for the rest of that run, from the top. Models too small for the conversation are skipped.">
      {shown.length > 0 && (
        <Box component="ol" sx={{ ...segmented, '&&': { borderRadius: 0, bgcolor: 'transparent' }, '& > *': { borderRadius: '6px', bgcolor: m3Tokens.surfaceContainerLow }, listStyle: 'none', p: 0, m: 0 }}>
          {shown.map((alias, i) => (
            <SettingRow
              key={alias} component="li" title={label(alias)} leading={<ShapeIcon size={40}>{i + 1}</ShapeIcon>}
              control={(
                <>
                  {i > 0 && <Tooltip title="Try earlier"><IconButton aria-label={`Try ${label(alias)} earlier`} onClick={() => raise(i)}><UpIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>}
                  <Tooltip title="Remove from the chain"><IconButton aria-label={`Remove ${label(alias)} from the chain`} onClick={() => onChange(shown.filter((a) => a !== alias))}><RemoveIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>
                </>
              )}
            />
          ))}
        </Box>
      )}
      {(unused.length > 0 || !shown.length) && (
        <SettingRow
          wide title="Add a fallback model" hint={unused.length ? undefined : 'Add models above first.'}
          control={unused.length > 0 && ((ids) => <Pick {...ids} value="" placeholder="Choose a model" options={unused.map((m) => ({ value: m.alias, label: m.label }))} onChange={(alias) => onChange([...shown, alias])} />)}
        />
      )}
    </SettingGroup>
  );
}
