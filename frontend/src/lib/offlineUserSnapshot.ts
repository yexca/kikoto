import type { CurrentUser } from "@/lib/accountApi";

// The minimal user snapshot that lets this device enter offline mode for a
// server, kept per server address.

export type OfflineUserSnapshot = Pick<CurrentUser, "id" | "username" | "displayName" | "permissions"> &
  Partial<Pick<CurrentUser, "role" | "uiLocale" | "passwordManagedBy">>;

export function offlineUserKey(serverUrl: string) {
  return `kikoto:offline-user:${encodeURIComponent(serverUrl)}`;
}

/** The snapshot of a confirmed user, as stored for offline mode. */
export function offlineUserSnapshot(user: CurrentUser): OfflineUserSnapshot {
  return {
    id: user.id,
    username: user.username,
    displayName: user.displayName,
    permissions: user.permissions,
    role: user.role,
    uiLocale: user.uiLocale,
    passwordManagedBy: user.passwordManagedBy,
  };
}

export function parseOfflineUserSnapshot(value: string | null | undefined): OfflineUserSnapshot | null {
  if (!value) return null;
  try {
    const parsed = JSON.parse(value) as Partial<OfflineUserSnapshot>;
    if (
      !Number.isSafeInteger(parsed.id) ||
      typeof parsed.username !== "string" ||
      !Array.isArray(parsed.permissions) ||
      parsed.permissions.some((permission) => typeof permission !== "string")
    )
      return null;
    return {
      id: parsed.id!,
      username: parsed.username,
      displayName: typeof parsed.displayName === "string" ? parsed.displayName : parsed.username,
      permissions: parsed.permissions,
      ...(typeof parsed.role === "string" ? { role: parsed.role } : {}),
      ...(typeof parsed.uiLocale === "string" ? { uiLocale: parsed.uiLocale } : {}),
      ...(parsed.passwordManagedBy === "environment" || parsed.passwordManagedBy === "account"
        ? { passwordManagedBy: parsed.passwordManagedBy }
        : {}),
    };
  } catch {
    return null;
  }
}

// Offline mode offers no account settings; an older snapshot without the field reads as an ordinary account.
const accountManaged: CurrentUser["passwordManagedBy"] = "account";

/** The signed-in viewer the server last confirmed, as offline mode presents them. */
export function offlineCurrentUser(snapshot: OfflineUserSnapshot): CurrentUser {
  return {
    id: snapshot.id,
    username: snapshot.username,
    displayName: snapshot.displayName,
    uiLocale: snapshot.uiLocale ?? "auto",
    role: snapshot.role ?? "user",
    permissions: snapshot.permissions,
    devMode: false,
    demoMode: false,
    passwordManagedBy: snapshot.passwordManagedBy ?? accountManaged,
  };
}
