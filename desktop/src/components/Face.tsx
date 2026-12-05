import { useEffect, useState } from 'preact/hooks';
import { serverUrl } from '../api';

export function useTick(name: string): number {
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const onStore = () => setTick((value) => value + 1);
    addEventListener(name, onStore);
    return () => removeEventListener(name, onStore);
  }, [name]);
  return tick;
}

export function Face({ url, kind, className }: { url?: string; kind?: string; className: string }) {
  if (!url) return <span class={className + ' face-empty'} />;
  const src = url.startsWith('http') ? url : serverUrl() + url;
  if (kind === 'video') return <video class={className} src={src} autoPlay muted loop playsInline />;
  return <img class={className} src={src} alt="" />;
}
