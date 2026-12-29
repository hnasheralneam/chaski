import { useSyncExternalStore } from 'react';

export type ExperienceProfile = 'general' | 'developer';

const KEY = 'chaski.profile';
const listeners = new Set<() => void>();

function readProfile(): ExperienceProfile {
  try {
    return localStorage.getItem(KEY) === 'developer' ? 'developer' : 'general';
  } catch {
    return 'general';
  }
}

let current: ExperienceProfile = readProfile();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getExperienceProfile(): ExperienceProfile {
  return current;
}

export function setExperienceProfile(next: ExperienceProfile) {
  if (current === next) return;
  current = next;
  try {
    localStorage.setItem(KEY, next);
  } catch {
    // Ignore storage errors (private mode, quota, etc.).
  }
  listeners.forEach((l) => l());
}

/** Reactive preference for General vs. Developer UI density and telemetry. */
export function useExperience() {
  const profile = useSyncExternalStore(subscribe, getExperienceProfile, (): ExperienceProfile => 'general');
  return {
    profile,
    isDeveloper: profile === 'developer',
    setProfile: setExperienceProfile,
  };
}
