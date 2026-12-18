import { create } from "zustand";
import { type User, UserManager, WebStorageStateStore } from "oidc-client-ts";
import { getEnv } from "@/utils/env";

interface AuthState {
  isSigningOut: boolean;
  redirectError: Error | null;
  isEnabled: boolean;
  isReady: boolean;
  token: string | null;
  expiresAt: number | null;
  userName: string | null;
  start: () => Promise<void>;
  login: () => Promise<void>;
  logout: () => Promise<void>;
}

type SetAuth = (state: Partial<AuthState>) => void;

const OIDC_PROVIDER = "oidc";

const isEnabled = getEnv("AUTH_PROVIDER").trim() === OIDC_PROVIDER;

// Created only when login is enabled, so tests and open deployments never touch it
let manager: UserManager | null = null;

// A login callback can be completed once, even when React runs effects twice
let starting: Promise<void> | null = null;
let redirecting: Promise<void> | null = null;

const userManager = (): UserManager => {
  if (!manager) {
    const origin = window.location.origin;
    manager = new UserManager({
      authority: getEnv("AUTH_AUTHORITY", `${origin}/auth/realms/argyll`),
      client_id: getEnv("AUTH_CLIENT_ID"),
      redirect_uri: `${origin}/`,
      post_logout_redirect_uri: `${origin}/`,
      response_type: "code",
      scope: "openid",
      automaticSilentRenew: true,
      userStore: new WebStorageStateStore({ store: window.sessionStorage }),
    });
  }
  return manager;
};

const login = () => {
  const { pathname, search } = window.location;
  redirecting ??= userManager()
    .signinRedirect({ state: pathname + search })
    .catch((error: unknown) => {
      redirecting = null;
      throw error;
    });
  return redirecting;
};

const MS_PER_SECOND = 1000;

const sessionOf = (user: User) => ({
  token: user.access_token,
  expiresAt: user.expires_at ? user.expires_at * MS_PER_SECOND : null,
  userName: String(user.profile.preferred_username ?? user.profile.sub),
});

const runRedirect = async (
  action: "login" | "logout",
  redirect: () => Promise<void>
) => {
  useAuthStore.setState({ redirectError: null });
  try {
    await redirect();
  } catch (error) {
    if (action === "login" && useAuthStore.getState().isSigningOut) return;
    useAuthStore.setState({
      isReady: false,
      redirectError: error instanceof Error ? error : new Error(String(error)),
    });
  }
};

export const signInAgain = async () => {
  const { isSigningOut, login } = useAuthStore.getState();
  if (!isSigningOut) await runRedirect("login", login);
};

// Finishes a login redirect or starts one, returning to the page that needed it
const startSession = async (set: SetAuth) => {
  const um = userManager();
  const params = new URLSearchParams(window.location.search);
  const isCallback = params.has("code") && params.has("state");
  const user = isCallback
    ? await um.signinRedirectCallback()
    : await um.getUser();
  if (isCallback) {
    const path = typeof user?.state === "string" ? user.state : "/";
    window.history.replaceState(null, "", path);
  }
  if (!user || user.expired) {
    await login();
    return;
  }
  um.events.addUserLoaded((next) => {
    if (!useAuthStore.getState().isSigningOut) set(sessionOf(next));
  });
  um.events.addSilentRenewError(() => void signInAgain());
  // Renewal can miss its window while the machine sleeps, so expiry renews once more
  um.events.addAccessTokenExpired(() => {
    void um.signinSilent().catch(signInAgain);
  });
  set({ ...sessionOf(user), isReady: true });
};

const useAuthStore = create<AuthState>()((set) => ({
  isSigningOut: false,
  redirectError: null,
  isEnabled,
  isReady: !isEnabled,
  token: null,
  expiresAt: null,
  userName: null,
  start: () => {
    if (!isEnabled) return Promise.resolve();
    starting ??= startSession(set);
    return starting;
  },
  login,
  logout: async () => {
    set({
      isSigningOut: true,
      isReady: false,
      token: null,
      expiresAt: null,
      userName: null,
    });
    await runRedirect("logout", () => userManager().signoutRedirect());
  },
}));

export { useAuthStore };
