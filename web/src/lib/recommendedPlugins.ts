import type { PluginCatalogEntry } from '../types';

/** The official plugins setup recommends, most useful first, and what one needs before it works. */
const CORE: { id: string; needs?: string }[] = [
  { id: 'office' },
  { id: 'desktop', needs: 'Needs the desktop container, which is an option of the installer.' },
  { id: 'playwright', needs: 'Needs a running Playwright MCP server and PLAYWRIGHT_MCP_URL.' },
];

export interface RecommendedPlugin {
  entry: PluginCatalogEntry;
  /** What is left to do after installing it. */
  needs?: string;
}

/**
 * Picks the recommended plugins out of the official ones. In a workspace that an organization manages, the user cannot
 * add containers or servers, so only plugins that work by themselves are left.
 */
export function recommendedPlugins(catalog: PluginCatalogEntry[], managed: boolean): RecommendedPlugin[] {
  return CORE.flatMap(({ id, needs }) => {
    const entry = catalog.find((p) => p.id === id);
    return entry && !(managed && needs) ? [{ entry, needs }] : [];
  });
}
