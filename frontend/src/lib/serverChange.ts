import { forgetOfflineAccount } from "@/lib/offlineStore";
import { clearStoredServerURL, getStoredServerURL } from "@/lib/serverConfig";

/**
 * Forgets the configured server so the next start asks for one. The device
 * keeps its downloads, but no longer opens offline as this server's account.
 */
export async function leaveStoredServer() {
  await forgetOfflineAccount(getStoredServerURL());
  await clearStoredServerURL();
}
