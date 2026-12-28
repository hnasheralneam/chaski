import { useEffect, useState } from 'react';

/** A value that changes many times a second. Only components that use it render again, not everything around them. */
export class Feed<T> {
  value: T;
  private readonly listeners = new Set<(value: T) => void>();

  constructor(value: T) { this.value = value; }

  set(value: T) {
    this.value = value;
    for (const l of this.listeners) l(value);
  }

  subscribe(listener: (value: T) => void) {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  }
}

/** While not active, the component keeps the last value and is not rendered for new ones. */
export function useFeed<T>(feed: Feed<T>, active = true): T {
  const [value, setValue] = useState(feed.value);
  useEffect(() => {
    if (!active) return;
    setValue(feed.value);
    return feed.subscribe(setValue);
  }, [feed, active]);
  return value;
}
