import { localStore } from './browserStorage';

/** Whether the flag is set. Unavailable storage (Safari private mode, a blocked origin) reads
 *  as "not set": showing something again to someone who closed it is a
 *  smaller harm than a throw in the page. */
export function readFlag(key: string): boolean {
  try {
    return localStore()?.getItem(key) === '1';
  } catch {
    return false;
  }
}

export function writeFlag(key: string): void {
  try {
    localStore()?.setItem(key, '1');
  } catch {
    /* storage unavailable; the flag lasts for this page only */
  }
}
