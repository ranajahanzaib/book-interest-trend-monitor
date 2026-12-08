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

export type AnalyticalRecord = {
  snapshot_id: string;
  date: string | null;
  work_id: string | null;
  subject_id: string | null;
  shelf: string | null;
  metric: string;
  normalization: string;
  attribution: string | null;
  interval: string;
  comparison_period: string | null;
  observation_count: number;
  anomaly_id: string | null;
  search_text: string | null;
  value: number | null;
  [key: string]: unknown;
};

export type WorkSummaryRecord = AnalyticalRecord & {
  rating_mean: number | null;
  rating_count: number | null;
  shelf_count: number | null;
};

export type SnapshotRecord = AnalyticalRecord & {
  mode: string;
  sample_prefix: boolean;
  warning: string | null;
};

export type DatasetHealthRecord = AnalyticalRecord & {
  rows_accepted: number;
  rows_rejected: number;
  complete: boolean;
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
    | "format"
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
    apiGet<AnalyticalRecord[]>("/api/v1/overview", filters, signal),
  activity: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/activity", filters, signal),
  trends: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/trends", filters, signal),
  works: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<WorkSummaryRecord[]>("/api/v1/works", filters, signal),
  work: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<WorkSummaryRecord[]>(
      `/api/v1/works/${encodeURIComponent(id)}`,
      filters,
      signal,
    ),
  workActivity: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/works/${encodeURIComponent(id)}/activity`,
      filters,
      signal,
    ),
  workRatings: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/works/${encodeURIComponent(id)}/ratings`,
      filters,
      signal,
    ),
  workShelves: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/works/${encodeURIComponent(id)}/shelves`,
      filters,
      signal,
    ),
  subjects: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/subjects", filters, signal),
  subject: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/subjects/${encodeURIComponent(id)}`,
      filters,
      signal,
    ),
  subjectActivity: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/subjects/${encodeURIComponent(id)}/activity`,
      filters,
      signal,
    ),
  subjectWorks: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<WorkSummaryRecord[]>(
      `/api/v1/subjects/${encodeURIComponent(id)}/works`,
      filters,
      signal,
    ),
  ratingDistribution: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/ratings/distribution", filters, signal),
  ratingHistory: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/ratings/history", filters, signal),
  shelfComposition: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/shelves/composition", filters, signal),
  anomalies: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/anomalies", filters, signal),
  anomaly: (id: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      `/api/v1/anomalies/${encodeURIComponent(id)}`,
      filters,
      signal,
    ),
  seasonality: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/seasonality", filters, signal),
  compare: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/compare", filters, signal),
  snapshots: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<SnapshotRecord[]>("/api/v1/snapshots", filters, signal),
  snapshotCompare: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/snapshots/compare", filters, signal),
  datasets: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<SnapshotRecord[]>("/api/v1/datasets", filters, signal),
  datasetHealth: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<DatasetHealthRecord[]>("/api/v1/datasets/health", filters, signal),
  search: (q: string, filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>(
      "/api/v1/search",
      { ...filters, q },
      signal,
    ),
  export: (filters?: Filters, signal?: AbortSignal) =>
    apiGet<AnalyticalRecord[]>("/api/v1/export", filters, signal),
};
