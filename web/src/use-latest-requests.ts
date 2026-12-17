import { useRef } from 'react';

/**
 * Loading requests: only the latest request per channel may write state.
 * Callers do `const seq = begin(ch); ... if (!isLatest(ch, seq)) return;`.
 */
export interface LatestRequests {
  begin: (channel: string) => number;
  isLatest: (channel: string, seq: number) => boolean;
}

export function useLatestRequests(): LatestRequests {
  const stateRef = useRef<{ seqs: Map<string, number>; api: LatestRequests } | null>(null);
  if (stateRef.current === null) {
    const seqs = new Map<string, number>();
    stateRef.current = {
      seqs,
      api: {
        begin: (channel: string): number => {
          const next = (seqs.get(channel) ?? 0) + 1;
          seqs.set(channel, next);
          return next;
        },
        isLatest: (channel: string, seq: number): boolean => seqs.get(channel) === seq,
      },
    };
  }
  return stateRef.current.api;
}
