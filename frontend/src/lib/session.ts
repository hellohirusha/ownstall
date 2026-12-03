







export type SessionScope = "tenant" | "buyer" | "admin";

export const SESSION_STATE_CHANGED_EVENT = "ownstall:session-state-changed";

function notifySessionStateChanged(): void {
  window.dispatchEvent(new Event(SESSION_STATE_CHANGED_EVENT));
}

export interface SessionUser {
  id: string;
  email: string;
  role?: string;
  tenant_id?: string;
  first_name?: string;
  last_name?: string;
}

interface ScopeKeys {
  access: string;
  refresh: string;
  user: string;
}

const KEYS: Record<SessionScope, ScopeKeys> = {
  tenant: {
    access: "access_token",
    refresh: "refresh_token",
    user: "user",
  },
  buyer: {
    access: "buyer_access_token",
    refresh: "buyer_refresh_token",
    user: "buyer_user",
  },
  admin: {
    access: "admin_access_token",
    refresh: "admin_refresh_token",
    user: "admin_user",
  },
};

export function saveSession(
  scope: SessionScope,
  tokens: { access_token: string; refresh_token: string; user: SessionUser; },
): void {
  const keys = KEYS[scope];
  localStorage.setItem(keys.access, tokens.access_token);
  localStorage.setItem(keys.refresh, tokens.refresh_token);
  localStorage.setItem(keys.user, JSON.stringify(tokens.user));
  notifySessionStateChanged();
}

export function clearSession(scope: SessionScope): void {
  const keys = KEYS[scope];
  localStorage.removeItem(keys.access);
  localStorage.removeItem(keys.refresh);
  localStorage.removeItem(keys.user);
  notifySessionStateChanged();
}

export function getAccessToken(scope: SessionScope): string | null {
  return localStorage.getItem(KEYS[scope].access);
}

export function getRefreshToken(scope: SessionScope): string | null {
  return localStorage.getItem(KEYS[scope].refresh);
}

export function getSessionUser(scope: SessionScope): SessionUser | null {
  const raw = localStorage.getItem(KEYS[scope].user);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as SessionUser;
  } catch {
    return null;
  }
}

export function isSignedIn(scope: SessionScope): boolean {
  return !!getAccessToken(scope);
}





export function scopeForPath(pathname: string): SessionScope {
  if (pathname.startsWith("/platform")) return "admin";
  if (pathname.startsWith("/admin")) return "tenant";
  return "buyer";
}

export function currentScope(): SessionScope {
  return scopeForPath(window.location.pathname);
}


export const LOGIN_PATH: Record<SessionScope, string> = {
  tenant: "/login",
  buyer: "/account/login",
  admin: "/platform/login",
};

export const HOME_PATH: Record<SessionScope, string> = {
  tenant: "/admin/products",
  buyer: "/account",
  admin: "/platform",
};

const API_URL = process.env.REACT_APP_API_URL || "http://localhost:8080";



const REFRESH_ENDPOINT: Record<SessionScope, string> = {
  tenant: "/api/refresh",
  buyer: "/api/buyer/refresh",
  admin: "/api/admin/refresh",
};




export async function refreshAccessToken(
  scope: SessionScope,
): Promise<string | null> {
  const refreshToken = getRefreshToken(scope);
  if (!refreshToken) return null;

  try {
    const res = await fetch(`${API_URL}${REFRESH_ENDPOINT[scope]}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refresh_token: refreshToken }),
    });
    if (!res.ok) return null;

    const data = await res.json();
    if (!data.access_token) return null;

    localStorage.setItem(KEYS[scope].access, data.access_token);
    return data.access_token as string;
  } catch {
    return null;
  }
}
