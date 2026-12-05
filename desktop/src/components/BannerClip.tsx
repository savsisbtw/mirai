import { useEffect, useRef, useState } from 'preact/hooks';
import { serverUrl } from '../api';

type PreviewSource = { url: string; kind: 'hls' | 'mp4' };
type CapturableVideo = HTMLVideoElement & { captureStream?: () => MediaStream };

const duration = 3;
const cacheName = 'mirai-banner-clips-v1';
const maxClips = 24;
const maxBytes = 900 * 1024;
const formats = ['video/webm;codecs=vp9', 'video/webm;codecs=vp8'];

function waitForVideo(video: HTMLVideoElement, event: string, signal: AbortSignal, ready: () => boolean) {
  signal.throwIfAborted();
  if (ready()) return Promise.resolve();
  return new Promise<void>((resolve, reject) => {
    const cleanup = () => {
      video.removeEventListener(event, check);
      video.removeEventListener('error', failed);
      signal.removeEventListener('abort', failed);
    };
    const check = () => {
      if (!ready()) return;
      cleanup();
      resolve();
    };
    const failed = () => {
      cleanup();
      reject(signal.reason || new Error('Видеопоток недоступен'));
    };
    video.addEventListener(event, check);
    video.addEventListener('error', failed);
    signal.addEventListener('abort', failed, { once: true });
  });
}

async function recordClip(source: PreviewSource, mimeType: string, controller: AbortController): Promise<Blob> {
  const { signal } = controller;
  const video: CapturableVideo = document.createElement('video');
  video.crossOrigin = 'anonymous';
  video.muted = true;
  video.playsInline = true;
  video.preload = 'metadata';
  let release = () => {};
  let recorder: MediaRecorder | undefined;
  let track: MediaStreamTrack | undefined;
  let stopped = false;
  const stop = () => {
    if (stopped) return;
    stopped = true;
    if (recorder?.state === 'recording') recorder.stop();
    video.pause();
    track?.stop();
    release();
    video.removeAttribute('src');
    video.load();
  };
  signal.addEventListener('abort', stop, { once: true });
  try {
    if (source.kind === 'hls' && !video.canPlayType('application/vnd.apple.mpegurl')) {
      const { default: Hls } = await import('hls.js');
      signal.throwIfAborted();
      if (!Hls.isSupported()) throw new Error('HLS недоступен');
      const hls = new Hls({ startPosition: 12, maxBufferLength: 5, maxMaxBufferLength: 7, backBufferLength: 4, testBandwidth: false });
      release = () => hls.destroy();
      hls.on(Hls.Events.ERROR, (_event, error) => {
        if (error.fatal) controller.abort(new Error('Видеопоток недоступен'));
      });
      hls.attachMedia(video);
      hls.loadSource(source.url);
    } else video.src = source.url;
    await waitForVideo(video, 'loadedmetadata', signal, () => video.readyState >= 1);
    const start = Number.isFinite(video.duration) ? Math.min(12, Math.max(0, video.duration - duration - 1)) : 12;
    if (Math.abs(video.currentTime - start) > 0.1) video.currentTime = start;
    await video.play();
    signal.throwIfAborted();
    track = video.captureStream?.().getVideoTracks()[0];
    if (!track) throw new Error('Запись видео недоступна');
    const recording = new MediaRecorder(new MediaStream([track]), { mimeType, videoBitsPerSecond: 1_600_000 });
    recorder = recording;
    const chunks: Blob[] = [];
    recording.addEventListener('dataavailable', (event) => {
      if (event.data.size) chunks.push(event.data);
    });
    const result = new Promise<Blob>((resolve) => {
      recording.addEventListener('stop', () => resolve(new Blob(chunks, { type: mimeType })), { once: true });
    });
    const until = video.currentTime + duration;
    recording.start();
    await waitForVideo(video, 'timeupdate', signal, () => video.currentTime >= until || video.ended);
    recording.stop();
    const clip = await result;
    if (!clip.size || clip.size > maxBytes) throw new Error('Превью недоступно');
    return clip;
  } finally {
    signal.removeEventListener('abort', stop);
    stop();
  }
}

async function getClip(titleId: string, episode: string, controller: AbortController) {
  const key = new URL('/mirai-banner-clips/' + encodeURIComponent(titleId) + '/' + encodeURIComponent(episode), location.origin);
  const cache = await window.caches?.open(cacheName).catch(() => undefined);
  const cached = await cache?.match(key).catch(() => undefined);
  if (cached) return cached.blob();
  const mimeType = formats.find((type) => window.MediaRecorder?.isTypeSupported(type));
  if (!mimeType) throw new Error('Формат превью недоступен');
  const response = await fetch(serverUrl() + '/v1/preview/' + encodeURIComponent(titleId) + '?episode=' + encodeURIComponent(episode), {
    signal: controller.signal,
  });
  if (!response.ok) throw new Error('Превью недоступно');
  const preview = await response.json() as PreviewSource;
  const clip = await recordClip(preview, mimeType, controller);
  if (cache) {
    await cache.put(key, new Response(clip)).then(async () => {
      const keys = await cache.keys();
      await Promise.all(keys.slice(0, Math.max(0, keys.length - maxClips)).map((old) => cache.delete(old)));
    }).catch(() => undefined);
  }
  return clip;
}

export function BannerClip({ titleId, episode }: { titleId: string; episode: string }) {
  const element = useRef<HTMLVideoElement>(null);
  const [visible, setVisible] = useState(false);
  const [url, setUrl] = useState('');
  const [playing, setPlaying] = useState(false);

  useEffect(() => {
    const target = element.current?.parentElement;
    if (!target) return;
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    let intersects = false;
    const update = () => setVisible(intersects && !document.hidden && !motion.matches);
    const observer = new IntersectionObserver(([entry]) => {
      intersects = entry.intersectionRatio >= 0.5;
      update();
    }, { threshold: 0.5 });
    observer.observe(target);
    document.addEventListener('visibilitychange', update);
    motion.addEventListener('change', update);
    return () => {
      observer.disconnect();
      document.removeEventListener('visibilitychange', update);
      motion.removeEventListener('change', update);
    };
  }, []);

  useEffect(() => {
    if (!visible || !episode) return;
    const controller = new AbortController();
    let clipUrl = '';
    const begin = window.setTimeout(() => {
      const timeout = window.setTimeout(() => controller.abort(), 20000);
      void getClip(titleId, episode, controller).then((clip) => {
        if (controller.signal.aborted) return;
        clipUrl = URL.createObjectURL(clip);
        setUrl(clipUrl);
      }).catch(() => undefined).finally(() => clearTimeout(timeout));
    }, 350);
    return () => {
      clearTimeout(begin);
      controller.abort();
      if (clipUrl) URL.revokeObjectURL(clipUrl);
      setPlaying(false);
      setUrl('');
    };
  }, [titleId, episode, visible]);

  return (
    <video
      class="title-clip"
      ref={element}
      src={visible ? url || undefined : undefined}
      data-playing={playing && visible ? '' : undefined}
      muted
      playsInline
      loop
      autoPlay
      onPlaying={() => setPlaying(true)}
      onError={() => setPlaying(false)}
    />
  );
}
