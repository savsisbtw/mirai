import { useEffect, useState } from 'preact/hooks';
import { accountFetch, AccountError, getToken, setToken, type Account, type Invite } from '../account';
import { Face, useTick } from '../components/Face';
import { PageHead } from '../components/Common';
import type { Route } from '../router';

type Room = { id: string; host: string; titleName?: string; titleId?: string; created: number };
type Member = { id: string; username: string; nick: string; avatar?: string; avatarKind?: string };
type ChatMessage = { id: string; room: string; user: string; text: string; at: number };

function Join({ onReady }: { onReady: (account: Account) => void }) {
  const [nick, setNick] = useState('');
  const [username, setUsername] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState('');

  const submit = async () => {
    setError('');
    if (!file) {
      setError('Нужна аватарка');
      return;
    }
    try {
      const account = await accountFetch<Account>('/v1/account', {
        method: 'POST',
        body: JSON.stringify({ username, nick })
      });
      if (account.token) setToken(account.token);
      const body = new FormData();
      body.set('file', file);
      const next = await accountFetch<Account>('/v1/me/avatar', { method: 'POST', body });
      if (typeof Notification !== 'undefined' && Notification.permission === 'default') {
        Notification.requestPermission().catch(() => undefined);
      }
      onReady(next);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Не вышло');
    }
  };

  return (
    <form
      class="account-form"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <label>
        Ник
        <input value={nick} maxlength={32} onInput={(event) => setNick(event.currentTarget.value)} />
      </label>
      <label>
        Юзернейм
        <span class="at-field">
          <i>@</i>
          <input value={username} maxlength={20} spellcheck={false} onInput={(event) => setUsername(event.currentTarget.value)} />
        </span>
      </label>
      <label>
        Аватарка
        <input type="file" accept="image/*,video/mp4,video/webm" onChange={(event) => setFile(event.currentTarget.files?.[0] || null)} />
      </label>
      {error && <p class="form-error">{error}</p>}
      <button type="submit" class="btn btn-primary">Создать</button>
    </form>
  );
}

function Ring({ until }: { until: number }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 100);
    return () => clearInterval(timer);
  }, []);
  const left = Math.max(0, until - now);
  const offset = 94.248 * (1 - left / 30000);
  return (
    <span class="cd" aria-label={'Кулдаун ' + Math.ceil(left / 1000)}>
      <svg viewBox="0 0 36 36">
        <circle cx="18" cy="18" r="15" />
        <circle cx="18" cy="18" r="15" style={{ strokeDasharray: '94.248', strokeDashoffset: String(offset) }} />
      </svg>
      <b>{Math.ceil(left / 1000)}</b>
    </span>
  );
}

function RoomChat({ roomId }: { roomId: string }) {
  const [members, setMembers] = useState<Member[]>([]);
  const [room, setRoom] = useState<Room | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    let stop = false;
    const load = async () => {
      try {
        const [info, list] = await Promise.all([
          accountFetch<{ room: Room; members: Member[] }>('/v1/rooms/' + roomId),
          accountFetch<ChatMessage[]>('/v1/rooms/' + roomId + '/messages')
        ]);
        if (stop) return;
        setRoom(info.room);
        setMembers(info.members);
        setMessages(list);
        setError('');
      } catch (reason) {
        if (!stop) setError(reason instanceof Error ? reason.message : 'Комната недоступна');
      }
    };
    load();
    const timer = window.setInterval(load, 2000);
    return () => {
      stop = true;
      clearInterval(timer);
    };
  }, [roomId]);

  const send = async () => {
    const value = text.trim();
    if (!value) return;
    setText('');
    try {
      await accountFetch('/v1/rooms/' + roomId + '/messages', { method: 'POST', body: JSON.stringify({ text: value }) });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Не отправилось');
    }
  };

  const nick = (id: string) => members.find((item) => item.id === id)?.nick || 'кто-то';

  return (
    <section class="room">
      <header class="room-head">
        <div>
          <p class="title-stamp"><span class="kana" aria-hidden="true">部屋</span><span>комната</span></p>
          <h2>{room?.titleName || 'Смотрим вместе'}</h2>
        </div>
        <ul class="room-people">
          {members.map((item) => (
            <li key={item.id}>
              <Face url={item.avatar} kind={item.avatarKind} className="room-face" />
              <a href={'#/u/' + item.username}>{item.nick}</a>
            </li>
          ))}
        </ul>
      </header>
      <div class="chat">
        {messages.length === 0 && <p class="chat-empty">Чат пустой</p>}
        {messages.map((item) => (
          <p key={item.id} class="chat-line">
            <b>{nick(item.user)}</b>
            <span>{item.text}</span>
          </p>
        ))}
      </div>
      <form
        class="chat-form"
        onSubmit={(event) => {
          event.preventDefault();
          send();
        }}
      >
        <input value={text} maxlength={500} placeholder="Сообщение" onInput={(event) => setText(event.currentTarget.value)} />
        <button type="submit" class="btn btn-primary">Отправить</button>
      </form>
      {error && <p class="form-error">{error}</p>}
    </section>
  );
}

export function Together({ route }: { route: Route }) {
  const tick = useTick('mirai-account');
  const [me, setMe] = useState<Account | null>(null);
  const [ready, setReady] = useState(false);
  const [until, setUntil] = useState(0);
  const [error, setError] = useState('');
  const [invites, setInvites] = useState<Invite[]>([]);
  const roomId = route.query.get('room') || '';

  useEffect(() => {
    if (!getToken()) {
      setMe(null);
      setReady(true);
      return;
    }
    let stop = false;
    accountFetch<Account>('/v1/me')
      .then((account) => {
        if (stop) return;
        setMe(account);
        if (account.inviteAt) setUntil(account.inviteAt + 30000);
        setReady(true);
      })
      .catch(() => {
        if (!stop) {
          setToken('');
          setReady(true);
        }
      });
    return () => {
      stop = true;
    };
  }, [tick]);

  useEffect(() => {
    if (!me) return;
    let stop = false;
    const load = () => {
      accountFetch<Invite[]>('/v1/invites')
        .then((list) => {
          if (!stop) setInvites(list);
        })
        .catch(() => undefined);
    };
    load();
    const timer = window.setInterval(load, 4000);
    return () => {
      stop = true;
      clearInterval(timer);
    };
  }, [me]);

  const invite = async (username: string, titleName: string) => {
    setError('');
    try {
      const result = await accountFetch<{ room: Room; retryAt: number }>('/v1/rooms', {
        method: 'POST',
        body: JSON.stringify({ username, titleName, titleId: route.query.get('id') || '' })
      });
      setUntil(result.retryAt);
      location.hash = '#/together?room=' + result.room.id;
    } catch (reason) {
      if (reason instanceof AccountError && reason.retryAt) setUntil(reason.retryAt);
      setError(reason instanceof Error ? reason.message : 'Не вышло');
    }
  };

  const cooling = until > Date.now();

  return (
    <div class="page together-page">
      <PageHead kana="一緒" title="Вместе" />
      {!ready ? null : !me ? (
        <Join onReady={setMe} />
      ) : (
        <>
          <section class="invite-box">
            <p class="invite-you">Вы @{me.username}</p>
            {invites.length > 0 && (
              <ul class="invite-list">
                {invites.map((item) => (
                  <li key={item.id}>
                    <span>Вас пригласил {item.fromNick}</span>
                    <button
                      type="button"
                      class="btn btn-primary"
                      onClick={async () => {
                        await accountFetch('/v1/invites/' + item.id + '/accept', { method: 'POST' });
                        location.hash = '#/together?room=' + item.room;
                      }}
                    >
                      В комнату
                    </button>
                  </li>
                ))}
              </ul>
            )}
            <form
              class="invite-form"
              onSubmit={(event) => {
                event.preventDefault();
                if (cooling) return;
                const data = new FormData(event.currentTarget);
                invite(String(data.get('username') || ''), String(data.get('title') || ''));
              }}
            >
              <label>
                Кого звать
                <span class="at-field">
                  <i>@</i>
                  <input name="username" spellcheck={false} defaultValue="" />
                </span>
              </label>
              <label>
                Что смотрим
                <input name="title" defaultValue={route.query.get('title') || ''} />
              </label>
              {cooling ? <Ring until={until} /> : <button type="submit" class="btn btn-primary">Пригласить</button>}
            </form>
            {error && <p class="form-error">{error}</p>}
          </section>
          {roomId && <RoomChat roomId={roomId} />}
        </>
      )}
    </div>
  );
}
