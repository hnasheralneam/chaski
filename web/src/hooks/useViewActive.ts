import { createContext, useContext } from 'react';

/** Whether the enclosing cached view is currently visible. Defaults to true outside a cached view. */
export const ViewActiveContext = createContext(true);

export function useViewActive(): boolean {
  return useContext(ViewActiveContext);
}
