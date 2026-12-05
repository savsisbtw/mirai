import { useEffect, useRef, useState } from 'preact/hooks';
import { accountFetch, getToken, type Account, type Invite } from '../account';
import { Face, useTick } from './Face';

export function InviteWatch() {
  const tick = useTick('mirai-account');
  const [toast, setToast] = useState<Invite | null>(null);
  const [visible, setVisible] = useState(false);
  const [count, setCount] = useState(0);
  const seen = useRef(new Set<string>());

  useEffect(() => {
    if (!getToken()) {
      setCount(0);
      setVisible(false);
      return;
    }
    let stop = false;
    const look = async () => {
      try {
        const [me, list] = await Promise.all([
          accountFetch<Account>('/v1/me'),
          accountFetch<Invite[]>('/v1/invites')
        ]);
        if (stop) return;
        setCount(list.length);
        const fresh = list.find((item) => !seen.current.has(item.id));
        list.forEach((item) => seen.current.add(item.id));
        if (!fresh || me.dnd) return;
        setToast(fresh);
        setVisible(true);
        const text = 'Вас пригласил ' + fresh.fromNick;
        if (typeof Notification !== 'undefined') {
          if (Notification.permission === 'granted') new Notification('Mirai', { body: text });
          else if (Notification.permission === 'default') Notification.requestPermission().catch(() => undefined);
        }
      } catch {
        if (!stop) setCount(0);
      }
    };
    look();
    const timer = window.setInterval(look, 4000);
    return () => {
      stop = true;
      clearInterval(timer);
    };
  }, [tick]);

  useEffect(() => {
    document.documentElement.dataset.invites = count > 0 ? String(count) : '';
  }, [count]);

  if (!toast) return null;
  const answer = async (accept: boolean) => {
    const room = toast.room;
    const id = toast.id;
    setVisible(false);
    try {
      await accountFetch('/v1/invites/' + id + (accept ? '/accept' : '/decline'), { method: 'POST' });
      if (accept) location.hash = '#/together?room=' + room;
    } catch {
      return;
    }
  };

  return (
    <aside class="invite-toast dismissible" hidden={!visible} inert={!visible}>
      <Face url={toast.fromAvatar} kind={toast.avatarKind} className="invite-face" />
      <div>
        <p class="invite-title">Вас пригласил {toast.fromNick}</p>
        <p class="invite-text">@{toast.fromUser}{toast.titleName ? ' · ' + toast.titleName : ''}</p>
        <div class="notice-actions">
          <button type="button" class="btn btn-primary" onClick={() => answer(true)}>В комнату</button>
          <button type="button" class="btn" onClick={() => answer(false)}>Не сейчас</button>
        </div>
      </div>
    </aside>
  );
}
