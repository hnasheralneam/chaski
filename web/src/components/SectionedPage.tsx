import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Stack, Typography, useMediaQuery, type Theme } from '@mui/material';
import { m3Tokens } from '../theme/m3';
import { SectionNav } from './SectionNav';

/** Makes a Box one of the sections that a SectionedPage can jump to. */
export const sectionProps = (title: string) => ({ component: 'section', 'data-section': title, 'aria-label': title, tabIndex: -1 }) as const;

interface Props {
  title: string;
  /** Titles of the sections among the children, in the order they appear. */
  sections: readonly string[];
  actions?: ReactNode;
  /** Optional controls kept in view below the title (for example a search bar). */
  toolbar?: ReactNode;
  /** Jumps to the named section whenever `key` changes. */
  scrollTo?: { section: string; key: number };
  error?: string;
  children: ReactNode;
}

/** A long page whose title stays in view, with a side panel to jump between its sections. */
export function SectionedPage({ title, sections, actions, toolbar, scrollTo, error, children }: Props) {
  const wide = useMediaQuery((t: Theme) => t.breakpoints.up('lg'));
  const scroller = useRef<HTMLDivElement>(null);
  const header = useRef<HTMLDivElement>(null);
  const [current, setCurrent] = useState(sections[0]);
  // The last sections cannot reach the top, so a picked one stays marked until the page is scrolled by hand.
  const picked = useRef(false);
  const release = () => { picked.current = false; };

  const sectionEls = () => [...(scroller.current?.querySelectorAll<HTMLElement>('[data-section]') ?? [])];

  const jump = useCallback((section: string) => {
    const el = sectionEls().find((s) => s.dataset.section === section);
    if (!el || !scroller.current || !header.current) return;
    picked.current = true;
    setCurrent(section);
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    scroller.current.scrollBy({ top: el.getBoundingClientRect().top - header.current.getBoundingClientRect().bottom, behavior: still ? 'auto' : 'smooth' });
    el.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    if (!scrollTo) return;
    const frame = requestAnimationFrame(() => jump(scrollTo.section));
    return () => cancelAnimationFrame(frame);
  }, [scrollTo, jump]);

  const onScroll = () => {
    const box = scroller.current;
    if (picked.current || !box || !header.current) return;
    const els = sectionEls();
    const line = header.current.getBoundingClientRect().bottom + 80;
    const atEnd = box.scrollTop > 0 && box.scrollHeight - box.scrollTop - box.clientHeight < 2;
    const el = atEnd ? els.at(-1) : els.filter((s) => s.getBoundingClientRect().top <= line).at(-1);
    setCurrent(el?.dataset.section ?? sections[0]);
  };

  const active = sections.includes(current) ? current : sections[0];
  const nav = sections.length > 0 && <SectionNav label={`${title} sections`} sections={sections} current={active} row={!wide} onJump={jump} />;
  const navTop = 108 + (error ? 32 : 0) + (toolbar ? 56 : 0);

  return (
    <Box ref={scroller} onScroll={onScroll} onWheel={release} onTouchMove={release} onPointerDown={release} onKeyDown={release} sx={{ flex: 1, minHeight: 0, overflow: 'auto', px: { xs: 2, md: 4 }, pb: 3, '& [data-section]': { outline: 'none' } }}>
      <Box sx={{ maxWidth: { xs: 880, lg: 1104 }, mx: 'auto' }}>
        <Box ref={header} sx={{ position: 'sticky', top: 0, zIndex: 2, bgcolor: m3Tokens.surface, mb: 1 }}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{ minHeight: { xs: 76, md: 100 } }}>
            <Typography component="h1" variant="h4" sx={{ flex: 1 }}>{title}</Typography>
            {actions}
          </Stack>
          {toolbar}
          {error && <Typography role="alert" variant="body2" color="error" sx={{ pb: 1.5 }}>{error}</Typography>}
          {!wide && nav}
        </Box>

        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 4 }}>
          {wide && nav && <Box sx={{ position: 'sticky', top: navTop, width: 192, flexShrink: 0 }}>{nav}</Box>}
          <Box sx={{ flex: 1, minWidth: 0 }}>{children}</Box>
        </Box>
      </Box>
    </Box>
  );
}
