import { useLayoutEffect, useRef } from 'preact/hooks';
import { InviteWatch } from './components/Invites';
import { ContextMenu } from './components/Menu';
import { Logo, TitleBar } from './components/TitleBar';
import { Win10Notice } from './components/Win10Notice';
import { Catalog } from './pages/Catalog';
import { Home } from './pages/Home';
import { Favorites, History } from './pages/Library';
import { Profile } from './pages/Profile';
import { Schedule } from './pages/Schedule';
import { Settings } from './pages/Settings';
import { TitlePage } from './pages/TitlePage';
import { Together } from './pages/Together';
import { parseHash, useHash } from './router';

const navItems = [
  ['home', 'Главная'],
  ['catalog', 'Каталог'],
  ['schedule', 'Расписание'],
  ['favorites', 'Избранное'],
  ['history', 'История'],
  ['together', 'Вместе'],
  ['profile', 'Профиль'],
  ['settings', 'Настройки']
];

export function App() {
  const hash = useHash();
  const route = parseHash(hash);
  const main = useRef<HTMLElement>(null);
  const returnTo = useRef('#/catalog');

  useLayoutEffect(() => {
    if (main.current && route.name !== 'catalog') main.current.scrollTop = 0;
  }, [route.name, route.id]);

  useLayoutEffect(() => {
    if (route.name !== 'title') returnTo.current = hash || '#/';
  }, [route.name, hash]);

  let page;
  if (route.name === 'catalog') page = <Catalog route={route} />;
  else if (route.name === 'title') page = <TitlePage route={route} returnTo={returnTo.current} key={route.id} />;
  else if (route.name === 'schedule') page = <Schedule />;
  else if (route.name === 'favorites') page = <Favorites />;
  else if (route.name === 'history') page = <History />;
  else if (route.name === 'settings') page = <Settings />;
  else if (route.name === 'together') page = <Together route={route} />;
  else if (route.name === 'profile' || route.name === 'u') page = <Profile route={route} key={route.name + route.id} />;
  else page = <Home />;

  const activeName = route.name === 'title' ? 'catalog' : route.name === 'u' ? 'profile' : route.name;

  return (
    <div class="app">
      <TitleBar />
      <div class="shell">
        <nav class="rail" aria-label="Разделы">
          <a class="rail-logo" href="#/">
            <Logo size={28} />
          </a>
          {navItems.map(([name, label], index) => (
            <a key={name} class={activeName === name ? 'rail-link on' : 'rail-link'} href={'#/' + (name === 'home' ? '' : name)}>
              <span>{String(index + 1).padStart(2, '0')}</span>
              {label}
            </a>
          ))}
          <span class="rail-kana" aria-hidden="true">アニメ</span>
        </nav>
        <main ref={main}><div class="route-content" key={route.name}>{page}</div></main>
      </div>
      <Win10Notice />
      <ContextMenu />
      <InviteWatch />
    </div>
  );
}
