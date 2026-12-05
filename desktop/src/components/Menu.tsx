import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { getHistoryItem, isFavorite, removeHistory, toggleFavorite } from '../store';
import type { Brief } from '../types';

type MenuTarget = Brief;

type MenuState = {
  x: number;
  y: number;
  target: MenuTarget | null;
  selection: string;
};

function readTarget(node: HTMLElement | null): MenuTarget | null {
  const host = node?.closest('[data-title]') as HTMLElement | null;
  if (!host?.dataset.title || !host.dataset.name) return null;
  return {
    id: host.dataset.title,
    name: host.dataset.name,
    poster: host.dataset.poster || '',
    year: Number(host.dataset.year || 0),
    type: host.dataset.kind || ''
  };
}

export function titleAttrs(item: Brief): Record<string, string> {
  return {
    'data-title': item.id,
    'data-name': item.name,
    'data-poster': item.poster,
    'data-year': String(item.year || ''),
    'data-kind': item.type || ''
  };
}

async function copyText(value: string) {
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    const area = document.createElement('textarea');
    area.value = value;
    document.body.appendChild(area);
    area.select();
    document.execCommand('copy');
    area.remove();
  }
}

export function ContextMenu() {
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [visible, setVisible] = useState(false);
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const open = (event: MouseEvent) => {
      const node = event.target as HTMLElement | null;
      if (node?.closest('input, textarea, select')) return;
      event.preventDefault();
      const selection = window.getSelection()?.toString().trim() || '';
      const target = readTarget(node);
      if (!target && !selection) {
        setVisible(false);
        return;
      }
      setMenu({ x: event.clientX, y: event.clientY, target, selection });
      setVisible(true);
    };
    const close = () => setVisible(false);
    const away = (event: MouseEvent) => {
      if (event.button !== 0) return;
      if (box.current && event.target instanceof Node && box.current.contains(event.target)) return;
      close();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close();
    };
    document.addEventListener('contextmenu', open);
    document.addEventListener('mousedown', away);
    document.addEventListener('keydown', onKey);
    window.addEventListener('hashchange', close);
    window.addEventListener('resize', close);
    return () => {
      document.removeEventListener('contextmenu', open);
      document.removeEventListener('mousedown', away);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('hashchange', close);
      window.removeEventListener('resize', close);
    };
  }, []);

  useLayoutEffect(() => {
    const el = box.current;
    if (!el || !menu || !visible) return;
    const x = Math.max(8, Math.min(menu.x, window.innerWidth - el.offsetWidth - 8));
    const y = Math.max(8, Math.min(menu.y, window.innerHeight - el.offsetHeight - 8));
    el.style.left = x + 'px';
    el.style.top = y + 'px';
    el.style.transformOrigin = `${Math.max(0, Math.min(el.offsetWidth, menu.x - x))}px ${Math.max(0, Math.min(el.offsetHeight, menu.y - y))}px`;
  }, [menu, visible]);

  if (!menu) return null;
  const target = menu.target;
  const saved = target ? isFavorite(target.id) : false;
  const watched = target ? getHistoryItem(target.id) : undefined;
  const go = (play: boolean) => {
    if (!target) return;
    location.hash = '#/title/' + target.id + (play ? '?play=1' : '');
    setVisible(false);
  };
  const run = (action: () => void) => {
    action();
    setVisible(false);
  };

  return (
    <div class="ctx dismissible" hidden={!visible} inert={!visible} ref={box} style={{ left: menu.x, top: menu.y }} role="menu">
      {target && (
        <>
          <button type="button" role="menuitem" onClick={() => go(false)}>Открыть</button>
          <button type="button" role="menuitem" onClick={() => go(true)}>Смотреть</button>
          <span class="ctx-gap" />
          <button type="button" role="menuitem" onClick={() => run(() => toggleFavorite(target))}>
            {saved ? 'Убрать из избранного' : 'В избранное'}
          </button>
          {watched && (
            <button type="button" role="menuitem" onClick={() => run(() => removeHistory(target.id))}>
              Убрать из истории
            </button>
          )}
          <span class="ctx-gap" />
          <button type="button" role="menuitem" onClick={() => run(() => copyText(target.name))}>Копировать название</button>
        </>
      )}
      {menu.selection && (
        <button type="button" role="menuitem" onClick={() => run(() => copyText(menu.selection))}>Копировать текст</button>
      )}
    </div>
  );
}
