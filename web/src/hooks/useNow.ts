import { useEffect, useState } from 'react';
import { useViewActive } from './useViewActive';

/** The current time, renewed every second while the view is visible. */
export function useNow(): number {
  const viewActive = useViewActive();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!viewActive) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [viewActive]);
  return now;
}
