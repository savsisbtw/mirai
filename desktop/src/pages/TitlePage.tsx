import { useEffect, useRef, useState } from 'preact/hooks';
import { fetchJson, imageUrl, serverUrl, useApi } from '../api';
import { ErrorBox } from '../components/Common';
import { BannerClip } from '../components/BannerClip';
import { HlsPlayer } from '../components/HlsPlayer';
import type { Route } from '../router';
import { accountFetch, getToken, type Mark } from '../account';
import { titleAttrs } from '../components/Menu';
import { getHistoryItem, isFavorite, saveHistory, toggleFavorite, useLibrary } from '../store';
import type { Episode, TitleDetail, Voice } from '../types';

const statusLabels: Record<string, string> = {
  ongoing: 'Онгоинг',
  released: 'Вышло',
  announce: 'Анонс'
};

function RemotePlayer({
  episode,
  startAt,
  hasNext,
  onProgress,
  onNext
}: {
  episode: Episode;
  startAt: number;
  hasNext: boolean;
  onProgress: (position: number, duration: number) => void;
  onNext: () => void;
}) {
  const [mode, setMode] = useState<'wait' | 'hls' | 'embed' | 'error'>('wait');
  const [direct, setDirect] = useState<Episode | null>(null);

  useEffect(() => {
    let alive = true;
    setMode('wait');
    setDirect(null);
    const url = episode.url || '';
    if (!url) {
      setMode('error');
      return;
    }
    fetchJson<Pick<Episode, 'hls' | 'mp4' | 'opening' | 'ending'>>('/v1/stream?u=' + encodeURIComponent(url), 6500)
      .then((data) => {
        if (!alive) return;
        if (Object.keys(data.mp4 || data.hls || {}).length > 0) {
          setDirect({ ...episode, ...data, opening: data.opening || episode.opening, ending: data.ending || episode.ending });
          setMode('hls');
        } else setMode('embed');
      })
      .catch(() => {
        if (alive) setMode('embed');
      });
    return () => {
      alive = false;
    };
  }, [episode.url, episode.n]);

  if (mode === 'hls' && direct) {
    return <HlsPlayer episode={direct} startAt={startAt} hasNext={hasNext} onProgress={onProgress} onNext={onNext} onFatal={() => setMode('embed')} />;
  }
  if (mode === 'embed') {
    return (
      <iframe
        class="embed"
        title="Плеер Yummy"
        src={serverUrl() + '/v1/embed?u=' + encodeURIComponent(episode.url || '')}
        allow="autoplay; fullscreen"
        allowFullScreen
        sandbox="allow-scripts allow-same-origin"
        referrerPolicy="origin"
      />
    );
  }
  if (mode === 'error') return <div class="player-loading">Серия недоступна. Выбери другую озвучку.</div>;
  return <div class="player-loading" role="status"><span>Загружаем видео</span></div>;
}

const markLabels = [
  ['plan', 'Буду смотреть'],
  ['watching', 'Смотрю'],
  ['done', 'Досмотрел']
] as const;

function WatchState({ title }: { title: TitleDetail }) {
  const [status, setStatus] = useState('');
  useEffect(() => {
    if (!getToken()) {
      setStatus('');
      return;
    }
    let stop = false;
    accountFetch<{ username: string }>('/v1/me')
      .then((me) => accountFetch<{ marks: Mark[] }>('/v1/users/' + me.username))
      .then((data) => {
        if (stop) return;
        const found = (data.marks || []).find((item) => item.titleId === title.id);
        setStatus(found?.status || '');
      })
      .catch(() => undefined);
    return () => {
      stop = true;
    };
  }, [title.id]);

  const choose = (next: string) => {
    const value = status === next ? '' : next;
    accountFetch('/v1/me/marks', {
      method: 'PUT',
      body: JSON.stringify({ titleId: title.id, name: title.name, poster: title.poster, status: value })
    })
      .then(() => setStatus(value))
      .catch(() => undefined);
  };

  if (!getToken()) return null;

  return (
    <div class="mark-actions">
      {markLabels.map(([value, label]) => (
        <button type="button" key={value} class={status === value ? 'btn btn-on' : 'btn'} onClick={() => choose(value)}>
          {label}
        </button>
      ))}
      <a class="btn" href={'#/together?title=' + encodeURIComponent(title.name) + '&id=' + encodeURIComponent(title.id)}>Звать</a>
    </div>
  );
}

function pad(value: string): string {
  return /^\d+$/.test(value) ? value.padStart(2, '0') : value;
}

function TitleBanner({ preview, poster, titleId, episode }: { preview?: string; poster: string; titleId: string; episode: string }) {
  const [usePoster, setUsePoster] = useState(false);
  const [layout, setLayout] = useState<'waiting' | 'wide' | 'portrait' | 'missing'>('waiting');
  const source = usePoster ? poster : (preview || poster);
  return (
    <div class="title-still" data-layout={layout} aria-hidden="true">
      {source && layout !== 'missing' && (
        <img
          key={source}
          src={imageUrl(source.startsWith('/v1/img?') ? source + '&banner=1' : source)}
          alt=""
          decoding="async"
          fetchPriority="high"
          onLoad={({ currentTarget: image }) => setLayout(image.naturalWidth >= image.naturalHeight * 1.15 ? 'wide' : 'portrait')}
          onError={() => {
            if (source !== poster && poster) {
              setLayout('waiting');
              setUsePoster(true);
            } else setLayout('missing');
          }}
        />
      )}
      <BannerClip key={episode} titleId={titleId} episode={episode} />
    </div>
  );
}

function BackLink({ href }: { href: string }) {
  return <a class="btn title-return" href={href}><span aria-hidden="true">←</span> Назад</a>;
}

function Body({ title, route, returnTo }: { title: TitleDetail; route: Route; returnTo: string }) {
  const history = getHistoryItem(title.id);
  const wantedVoice = route.query.get('voice') || history?.voice;
  const firstVoice = title.voices.find((voice) => voice.id === wantedVoice)
    || title.voices.find((voice) => voice.source === 'yummy')
    || title.voices[0];
  const wantedEpisode = route.query.get('ep') || history?.ep;

  const [voiceId, setVoiceId] = useState(firstVoice?.id || '');
  const [episodeN, setEpisodeN] = useState(() => {
    const found = firstVoice?.episodes.find((item) => item.n === wantedEpisode);
    return found ? found.n : firstVoice?.episodes[0]?.n || '';
  });
  const [started, setStarted] = useState(route.query.get('play') === '1');
  const revision = useLibrary();
  const [favorite, setFavorite] = useState(isFavorite(title.id));
  useEffect(() => {
    setFavorite(isFavorite(title.id));
  }, [revision, title.id]);
  const player = useRef<HTMLDivElement>(null);

  const voice: Voice | undefined = title.voices.find((item) => item.id === voiceId);
  const episodes = voice?.episodes || [];
  const index = episodes.findIndex((item) => item.n === episodeN);
  const episode: Episode | undefined = episodes[index];

  useEffect(() => {
    if (started) player.current?.scrollIntoView({ block: 'nearest' });
  }, [started, voiceId, episodeN]);

  const record = (position: number, duration: number) => {
    saveHistory({
      id: title.id,
      name: title.name,
      poster: title.poster,
      year: title.year,
      type: title.type,
      ep: episodeN,
      voice: voiceId,
      pos: position,
      dur: duration,
      at: Date.now()
    });
  };

  const pickEpisode = (n: string) => {
    setEpisodeN(n);
    setStarted(true);
  };

  const pickVoice = (next: Voice) => {
    setVoiceId(next.id);
    if (!next.episodes.some((item) => item.n === episodeN)) setEpisodeN(next.episodes[0]?.n || '');
  };

  const goNext = () => {
    const next = episodes[index + 1];
    if (next) setEpisodeN(next.n);
  };

  const resumeAt = history && history.voice === voiceId && history.ep === episodeN && history.dur - history.pos > 30 ? history.pos : 0;
  const episodePreview = started
    ? episode?.preview || title.voices.find((item) => item.source === 'anilibria')?.episodes.find((item) => item.n === episodeN)?.preview
    : undefined;
  const preview = episodePreview || title.banner;

  return (
    <div class="page title-page" {...titleAttrs(title)}>
      <div class="title-sheet has-still">
        <TitleBanner key={preview || title.id} preview={preview} poster={title.backdrop || title.poster} titleId={title.id} episode={episodeN} />
        <BackLink href={returnTo} />
      <section class="title-head">
        <div class="title-poster">
          <img src={imageUrl(title.poster)} width="240" height="360" alt="" decoding="async" />
          <span class="card-tone" />
        </div>
        <div class="title-info">
          <p class="title-stamp">
            <span class="kana" aria-hidden="true">作品</span>
            <span>{title.sources.join(' + ')}</span>
          </p>
          <h1>{title.name}</h1>
          <p class="title-en">{[title.name_en, ...title.name_alt.slice(0, 2)].filter(Boolean).join(' / ')}</p>
          <ul class="tags">
            <li class="tag tag-red">{statusLabels[title.status]}</li>
            {title.year > 0 && <li class="tag">{title.year}</li>}
            <li class="tag">{title.type}</li>
            {title.season && <li class="tag">{title.season}</li>}
            {title.age && <li class="tag">{title.age}</li>}
            {title.episodes && <li class="tag">{title.episodes} эп.</li>}
            {title.rating > 0 && <li class="tag">★ {title.rating.toFixed(1)}</li>}
          </ul>
          <ul class="tags tags-genres">
            {title.genres.map((genre) => (
              <li class="tag tag-sticker" key={genre}>{genre}</li>
            ))}
          </ul>
          <p class="title-desc">{title.description || 'Описания пока нет.'}</p>
          <div class="hero-actions">
            {episode && (
              <button type="button" class="btn btn-primary" onClick={() => setStarted(true)}>
                {history ? 'Продолжить, серия ' + pad(episodeN) : 'Смотреть'}
              </button>
            )}
            <button
              type="button"
              class={favorite ? 'btn btn-on' : 'btn'}
              onClick={() => setFavorite(toggleFavorite(title))}
            >
              {favorite ? 'В избранном' : 'В избранное'}
            </button>
          </div>
          <WatchState title={title} />
        </div>
      </section>
      </div>

      {title.voices.length === 0 && (
        <div class="notice">
          <p class="notice-title">Видео пока нет</p>
          <p class="notice-text">Ни один из источников не отдал серии для этого тайтла.</p>
        </div>
      )}

      {voice && (
        <section class="watch" ref={player}>
          <div class="section-head">
            <span class="kana" aria-hidden="true">視聴</span>
            <h2>Просмотр</h2>
          </div>
          <div class="player-wrap" data-playing={started ? '' : undefined}>
            {started && episode ? (
              voice.kind === 'hls' ? (
                <HlsPlayer
                  key={voice.id + '/' + episode.n}
                  episode={episode}
                  startAt={resumeAt}
                  hasNext={index < episodes.length - 1}
                  onProgress={record}
                  onNext={goNext}
                />
              ) : (
                <RemotePlayer
                  key={voice.id + '/' + episode.n}
                  episode={episode}
                  startAt={resumeAt}
                  hasNext={index < episodes.length - 1}
                  onProgress={record}
                  onNext={goNext}
                />
              )
            ) : (
              <button type="button" class="player-idle" onClick={() => setStarted(true)} disabled={!episode}>
                <img src={imageUrl(title.backdrop || title.poster)} alt="" decoding="async" />
                <span class="player-idle-play">
                  <svg width="28" height="28" viewBox="0 0 28 28"><path d="M7 3l18 11L7 25z" fill="currentColor" /></svg>
                </span>
              </button>
            )}
          </div>

          <div class="voices">
            <span class="label">Озвучка</span>
            {title.voices.map((item) => (
              <button
                type="button"
                key={item.id}
                class={item.id === voiceId ? 'voice on' : 'voice'}
                onClick={() => pickVoice(item)}
              >
                {item.label}
                <small>{item.kind === 'hls' ? 'HLS' : item.player}</small>
              </button>
            ))}
          </div>

          <div class="episodes">
            {episodes.map((item) => (
              <button
                type="button"
                key={item.n}
                class={item.n === episodeN ? 'ep on' : 'ep'}
                title={item.title || ''}
                onClick={() => pickEpisode(item.n)}
              >
                <b>{pad(item.n)}</b>
                <span>{item.title || ' '}</span>
              </button>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

export function TitlePage({ route, returnTo }: { route: Route; returnTo: string }) {
  const { data, error, retry } = useApi<TitleDetail>('/v1/title/' + route.id);

  if (!data) {
    if (error) return <ErrorBox text={error} retry={retry} />;
    return (
      <div class="page title-page">
        <div class="title-sheet has-still" aria-busy="true">
          <div class="title-still" aria-hidden="true" />
          <BackLink href={returnTo} />
          <section class="title-head">
            <div class="title-poster card-empty" />
            <div class="title-info" />
          </section>
        </div>
      </div>
    );
  }

  return <Body key={data.id} title={data} route={route} returnTo={returnTo} />;
}
