import { useEffect, useState } from 'preact/hooks';
import { imageUrl } from '../api';
import { accountFetch, getToken, setToken, type Account, type Mark } from '../account';
import { Face, useTick } from '../components/Face';
import { titleAttrs } from '../components/Menu';
import type { Route } from '../router';

const groups = [
  ['plan', 'Вишлист'],
  ['watching', 'Смотрю'],
  ['done', 'Досмотрел']
] as const;

function upload(path: string, file: File, done: (account: Account) => void) {
  const body = new FormData();
  body.set('file', file);
  accountFetch<Account>(path, { method: 'POST', body }).then(done).catch(() => undefined);
}

function Sheet({ account, marks, own, onChange }: { account: Account; marks: Mark[]; own: boolean; onChange: (account: Account) => void }) {
  return (
    <div class="profile">
      <div class="banner">
        <Face url={account.banner} kind={account.bannerKind} className="banner-media" />
        {own && (
          <label class="banner-pick">
            Баннер
            <input
              type="file"
              accept="image/*,video/mp4,video/webm"
              onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                if (file) upload('/v1/me/banner', file, onChange);
              }}
            />
          </label>
        )}
      </div>
      <div class="profile-id">
        <label class="avatar-pick">
          <Face url={account.avatar} kind={account.avatarKind} className="avatar-face" />
          {own && (
            <input
              type="file"
              accept="image/*,video/mp4,video/webm"
              onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                if (file) upload('/v1/me/avatar', file, onChange);
              }}
            />
          )}
        </label>
        <div>
          <h1>{account.nick}</h1>
          <p class="title-en">@{account.username}</p>
          {own && (
            <label class="dnd">
              <input
                type="checkbox"
                checked={account.dnd}
                onChange={(event) => {
                  const dnd = event.currentTarget.checked;
                  accountFetch<Account>('/v1/me', { method: 'PATCH', body: JSON.stringify({ dnd }) }).then(onChange).catch(() => undefined);
                }}
              />
              Не беспокоить
            </label>
          )}
        </div>
      </div>
      {groups.map(([status, label]) => {
        const items = marks.filter((item) => item.status === status);
        return (
          <section key={status} class="mark-group">
            <h2>{label}</h2>
            {items.length === 0 ? <p class="chat-empty">Пусто</p> : (
              <div class="mark-row">
                {items.map((item) => (
                  <a
                    key={item.titleId}
                    class="mark-card"
                    href={'#/title/' + item.titleId}
                    {...titleAttrs({ id: item.titleId, name: item.name, poster: item.poster || '', year: 0, type: '' })}
                  >
                    {item.poster ? <img src={imageUrl(item.poster)} alt="" /> : <span class="face-empty" />}
                    <b>{item.name}</b>
                  </a>
                ))}
              </div>
            )}
          </section>
        );
      })}
    </div>
  );
}

export function Profile({ route }: { route: Route }) {
  const tick = useTick('mirai-account');
  const [account, setAccount] = useState<Account | null>(null);
  const [marks, setMarks] = useState<Mark[]>([]);
  const [own, setOwn] = useState(false);
  const [missing, setMissing] = useState(false);
  const looked = route.name === 'u' ? route.id : '';

  useEffect(() => {
    let stop = false;
    const load = async () => {
      if (looked) {
        try {
          const data = await accountFetch<{ user: Account; marks: Mark[] }>('/v1/users/' + encodeURIComponent(looked));
          if (stop) return;
          setAccount(data.user);
          setMarks(data.marks || []);
          const me = getToken() ? await accountFetch<Account>('/v1/me').catch(() => null) : null;
          setOwn(!!me && me.username === data.user.username);
          setMissing(false);
        } catch {
          if (!stop) setMissing(true);
        }
        return;
      }
      if (!getToken()) {
        setAccount(null);
        setOwn(true);
        return;
      }
      try {
        const me = await accountFetch<Account>('/v1/me');
        const data = await accountFetch<{ user: Account; marks: Mark[] }>('/v1/users/' + me.username);
        if (stop) return;
        setAccount({ ...data.user, dnd: me.dnd, token: me.token, inviteAt: me.inviteAt });
        setMarks(data.marks || []);
        setOwn(true);
        setMissing(false);
      } catch {
        if (!stop) setToken('');
      }
    };
    load();
    return () => {
      stop = true;
    };
  }, [looked, tick]);

  if (missing) {
    return (
      <div class="page">
        <p class="notice-title">Нет такого пользователя</p>
      </div>
    );
  }

  if (!looked && !account && own) {
    return (
      <div class="page">
        <p class="notice-title">Профиль</p>
        <p class="notice-text">Ник, @username и аватарка задаются во «Вместе».</p>
        <a class="btn btn-primary" href="#/together">Вместе</a>
      </div>
    );
  }

  if (!account) return <div class="page" />;

  return (
    <div class="page profile-page">
      <Sheet account={account} marks={marks} own={own} onChange={setAccount} />
    </div>
  );
}
