import { useEffect, useState } from 'preact/hooks';
import { flushSync } from 'preact/compat';

export type Route = {
  name: string;
  id: string;
  query: URLSearchParams;
};

export function parseHash(hash: string): Route {
  const [path, query = ''] = hash.replace(/^#/, '').split('?');
  const parts = path.split('/').filter(Boolean);
  return { name: parts[0] || 'home', id: decodeURIComponent(parts[1] || ''), query: new URLSearchParams(query) };
}

export function useHash(): string {
  const [hash, setHash] = useState(location.hash);
  useEffect(() => {
    let active: ViewTransition | undefined;
    let current = location.hash;
    const root = document.documentElement;
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    const update = () => {
      const next = location.hash;
      if (current === next) return;
      const from = parseHash(current);
      const to = parseHash(next);
      current = next;
      const opens = to.name === 'title' && (from.name !== 'title' || from.id !== to.id);
      const closes = from.name === 'title' && to.name !== 'title';
      if (active) {
        active.skipTransition();
        active = undefined;
        delete root.dataset.titleMotion;
        setHash(next);
        return;
      }
      if (!document.startViewTransition || motion.matches || (!opens && !closes)) {
        setHash(next);
        return;
      }
      root.dataset.titleMotion = opens ? 'open' : 'close';
      const transition = document.startViewTransition(() => {
        if (current === next) flushSync(() => setHash(next));
      });
      active = transition;
      const finish = () => {
        if (active !== transition) return;
        active = undefined;
        delete root.dataset.titleMotion;
      };
      void transition.finished.then(finish, finish);
    };
    addEventListener('hashchange', update);
    return () => {
      removeEventListener('hashchange', update);
      active?.skipTransition();
      delete root.dataset.titleMotion;
    };
  }, []);
  return hash;
}
