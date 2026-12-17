import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * Unsaved-editor guard: every "switch / close editor" path must go through
 * requestLeave(action), and beforeunload protects refresh/tab close.
 */
export interface UnsavedGuard {
  asking: boolean;
  reportDirty: (dirty: boolean) => void;
  requestLeave: (action: () => void) => void;
  keepEditing: () => void;
  discardChanges: () => void;
  reset: () => void;
}

export function useUnsavedGuard(): UnsavedGuard {
  const [dirty, setDirty] = useState(false);
  const [asking, setAsking] = useState(false);
  const actionRef = useRef<(() => void) | null>(null);

  const requestLeave = useCallback(
    (action: () => void): void => {
      if (!dirty) {
        action();
        return;
      }
      actionRef.current = action;
      setAsking(true);
    },
    [dirty],
  );

  const keepEditing = useCallback((): void => {
    actionRef.current = null;
    setAsking(false);
  }, []);

  const discardChanges = useCallback((): void => {
    const action = actionRef.current;
    actionRef.current = null;
    setAsking(false);
    setDirty(false);
    action?.();
  }, []);

  const reset = useCallback((): void => {
    actionRef.current = null;
    setAsking(false);
    setDirty(false);
  }, []);

  useEffect(() => {
    if (!dirty) return undefined;
    const onBeforeUnload = (event: BeforeUnloadEvent): void => {
      event.preventDefault();
      event.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [dirty]);

  return { asking, reportDirty: setDirty, requestLeave, keepEditing, discardChanges, reset };
}
