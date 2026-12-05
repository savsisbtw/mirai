import { serverUrl } from './api';

export type Account = {
  id: string;
  username: string;
  nick: string;
  avatar?: string;
  avatarKind?: string;
  banner?: string;
  bannerKind?: string;
  dnd: boolean;
  token?: string;
  inviteAt?: number;
};

export type Mark = {
  titleId: string;
  name: string;
  poster?: string;
  status: 'plan' | 'watching' | 'done';
  at: number;
};

export type Invite = {
  id: string;
  room: string;
  fromNick: string;
  fromUser: string;
  fromAvatar?: string;
  avatarKind?: string;
  titleName?: string;
  at: number;
};

const tokenKey = 'mirai.token';

export function getToken(): string {
  return localStorage.getItem(tokenKey) || '';
}

export function setToken(token: string) {
  if (token) localStorage.setItem(tokenKey, token);
  else localStorage.removeItem(tokenKey);
  dispatchEvent(new Event('mirai-account'));
}

export class AccountError extends Error {
  status: number;
  retryAt: number;
  constructor(message: string, status: number, retryAt = 0) {
    super(message);
    this.status = status;
    this.retryAt = retryAt;
  }
}

export async function accountFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const token = getToken();
  if (token) headers.set('Authorization', 'Bearer ' + token);
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const response = await fetch(serverUrl() + path, { ...init, headers });
  const data = await response.json().catch(() => null);
  if (!response.ok) {
    throw new AccountError(data?.error || 'Ошибка ' + response.status, response.status, data?.retryAt || 0);
  }
  return data as T;
}
