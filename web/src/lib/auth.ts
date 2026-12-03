const TOKEN_KEY = "vmt23_token";
const LEGACY_TOKEN_KEYS = ["artex_token", "CAUTIOUSMEMORY_token"] as const;
const COOKIE_MAX_AGE = 7 * 24 * 60 * 60; // 7 days (seconds)

export interface CurrentUser {
  id: string;
  name: string;
  username: string;
  email: string;
  avatar: string;
  role: string;
}

export const auth = {
  getToken(): string | null {
    if (typeof window === "undefined") return null;
    // Mock demo: no real login, return a fake token so the route guard passes and goes directly to the main interface.
    return (
      localStorage.getItem(TOKEN_KEY) ??
      localStorage.getItem("artex_token") ??
      (process.env.NEXT_PUBLIC_MOCK === "1" ? "mock-demo" : null)
    );
  },

  setToken(token: string): void {
    localStorage.setItem(TOKEN_KEY, token);
    // Sync write cookie for Next.js middleware server-side reading
    document.cookie = `${TOKEN_KEY}=${encodeURIComponent(token)}; path=/; max-age=${COOKIE_MAX_AGE}; SameSite=Lax`;
  },

  clearToken(): void {
    localStorage.removeItem(TOKEN_KEY);
    document.cookie = `${TOKEN_KEY}=; path=/; max-age=0`;
    for (const key of LEGACY_TOKEN_KEYS) {
      localStorage.removeItem(key);
      document.cookie = `${key}=; path=/; max-age=0`;
    }
  },

  // Parse current user from JWT payload sub field, for display only, no signature verification.
  getCurrentUser(): CurrentUser | null {
    const token = this.getToken();
    if (!token) return null;
    try {
      const parts = token.split(".");
      if (parts.length !== 3) return null;
      // base64url -> base64
      const payload = JSON.parse(atob(parts[1].replace(/-/g, "+").replace(/_/g, "/")));
      const username: string = payload.sub ?? "VMT-23";
      return { id: "1", name: username, username, email: "", avatar: "", role: "operator" };
    } catch {
      return null;
    }
  },
};
