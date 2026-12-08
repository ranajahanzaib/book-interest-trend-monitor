export type ApiMetadata = {
  snapshot_id: string;
  filters: Record<string, string>;
  metric_definition: string;
  observation_count: number;
  interval?: string;
  normalization?: string;
  coverage?: number | null;
  warnings: string[];
  has_more: boolean;
  next_cursor?: string;
};

export type ApiResponse<T> = { data: T; metadata: ApiMetadata };
export type ApiError = {
  error: { code: string; message: string; request_id: string };
};
export type Filters = Partial<
  Record<
    | "start_date"
    | "end_date"
    | "snapshot_id"
    | "interval"
    | "work_id"
    | "subject_id"
    | "shelf"
    | "metric"
    | "normalization"
    | "attribution"
    | "minimum_records"
    | "comparison_period"
    | "sort"
    | "cursor"
    | "q",
    string
  >
> & { limit?: number; offset?: number };

const env = (import.meta as ImportMeta & { env?: Record<string, string> }).env;
const baseURL =
  env?.VITE_API_URL || env?.NEXT_PUBLIC_API_URL || "http://localhost:8080";

export async function apiGet<T>(
  path: string,
  filters: Filters = {},
  signal?: AbortSignal,
): Promise<ApiResponse<T>> {
  const url = new URL(path, baseURL);
  for (const [key, value] of Object.entries(filters)) {
    if (value !== undefined && value !== "")
      url.searchParams.set(key, String(value));
  }
  const response = await fetch(url, {
    signal,
    headers: { Accept: "application/json" },
  });
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as ApiError | null;
    throw new Error(
      body?.error?.message ?? `API request failed (${response.status})`,
    );
  }
  return response.json() as Promise<ApiResponse<T>>;
}

export const api = {
  overview: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>("/api/v1/overview", filters, signal),
  activity: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>("/api/v1/activity", filters, signal),
  trends: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>("/api/v1/trends", filters, signal),
  works: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>("/api/v1/works", filters, signal),
  work: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>(
      `/api/v1/works/${encodeURIComponent(id)}`,
      filters,
      signal,
    ),
  workActivity: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>(
      `/api/v1/works/${encodeURIComponent(id)}/activity`,
      filters,
      signal,
    ),
  subjects: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>("/api/v1/subjects", filters, signal),
  search: (q: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<Record<string, unknown>[]>(
      "/api/v1/search",
      { ...filters, q },
      signal,
    ),
};
