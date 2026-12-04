import "server-only";
import { requireAccessToken } from "@/lib/auth/session";
import { apiRequest, type ApiRequestOptions } from "@/lib/api/client";

/** Calls the PLM API with the signed-in user's token. Server components and actions only. */
export async function plm<T>(path: string, opts: Omit<ApiRequestOptions, "token"> = {}): Promise<T> {
  const base = process.env.PLM_API_URL;
  if (!base) throw new Error("PLM_API_URL is not set");
  const token = await requireAccessToken();
  return apiRequest<T>(base, path, { ...opts, token });
}
