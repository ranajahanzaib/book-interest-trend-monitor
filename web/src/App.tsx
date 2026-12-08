import {
  Activity,
  ArrowDown,
  ArrowUp,
  ArrowUpRight,
  BookOpen,
  Check,
  Command,
  Database,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  LayoutDashboard,
  Link2,
  LoaderCircle,
  Moon,
  Search,
  Settings2,
  Sun,
  TrendingUp,
  X,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, apiGet, type Filters } from "./lib/api";

type Row = Record<string, unknown>;
type Snapshot = {
  snapshot_id: string;
  sample_prefix?: boolean;
  mode?: string;
  warning?: string;
};
type PanelKey = "signals" | "shelves" | "works" | "distribution";
const defaults: Record<PanelKey, boolean> = {
  signals: true,
  shelves: true,
  works: true,
  distribution: true,
};
function presetWindow(preset: string): [string, string] {
  if (preset === "all") return ["", ""];
  const end = new Date();
  const start = new Date(end);
  if (preset === "30d") start.setDate(start.getDate() - 29);
  else if (preset === "90d") start.setDate(start.getDate() - 89);
  else if (preset === "ytd") start.setMonth(0, 1);
  else return ["", ""];
  const iso = (date: Date) =>
    `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  return [iso(start), iso(end)];
}
function initialWindow(): [string, string] {
  const params = new URLSearchParams(window.location.search);
  const start = params.get("start_date") ?? "",
    end = params.get("end_date") ?? "";
  if (start || end) return [start, end];
  try {
    return presetWindow(
      localStorage.getItem("bookpulse-default-range") ?? "all",
    );
  } catch {
    return ["", ""];
  }
}

function useStored<T>(key: string, fallback: T): [T, (value: T) => void] {
  const [value, setValue] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key);
      return raw
        ? ({ ...(fallback as object), ...JSON.parse(raw) } as T)
        : fallback;
    } catch {
      return fallback;
    }
  });
  const update = (next: T) => {
    setValue(next);
    localStorage.setItem(key, JSON.stringify(next));
  };
  return [value, update];
}

function formatNumber(value: number) {
  return new Intl.NumberFormat("en", {
    notation: value > 9999 ? "compact" : "standard",
    maximumFractionDigits: 1,
  }).format(value);
}
function workURL(id: unknown) {
  return `https://openlibrary.org/works/${encodeURIComponent(String(id ?? "").replace(/^\/works\//, ""))}`;
}
function exportChart(
  format: "svg" | "png",
  snapshotID: string,
  filterSummary: string,
  interval: string,
) {
  const source = document.querySelector<SVGSVGElement>(".signal-chart");
  if (!source) return;
  const clone = source.cloneNode(true) as SVGSVGElement;
  const styles = getComputedStyle(document.documentElement);
  clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  const description = document.createElementNS(
    "http://www.w3.org/2000/svg",
    "desc",
  );
  description.textContent = `${interval} mean recorded rating, raw scale 0 to 5. Dataset snapshot: ${snapshotID}. Observation window: ${filterSummary}.`;
  clone.prepend(description);
  clone
    .querySelectorAll(".chart-grid")
    .forEach((node) =>
      node.setAttribute(
        "stroke",
        styles.getPropertyValue("--line-soft").trim(),
      ),
    );
  clone
    .querySelectorAll(".chart-axis")
    .forEach((node) =>
      node.setAttribute("fill", styles.getPropertyValue("--faint").trim()),
    );
  clone.querySelectorAll("circle").forEach((node) => {
    node.setAttribute("fill", styles.getPropertyValue("--mint").trim());
    node.setAttribute("stroke", styles.getPropertyValue("--panel").trim());
  });
  clone.querySelectorAll("path").forEach((node, index) => {
    if (index === 1)
      node.setAttribute("stroke", styles.getPropertyValue("--mint").trim());
  });
  clone
    .querySelectorAll("stop")
    .forEach((node) =>
      node.setAttribute("stop-color", styles.getPropertyValue("--mint").trim()),
    );
  clone.setAttribute("width", "1400");
  clone.setAttribute("height", "440");
  const svgBlob = new Blob([new XMLSerializer().serializeToString(clone)], {
    type: "image/svg+xml;charset=utf-8",
  });
  const download = (blob: Blob, extension: string) => {
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `rating-signal.${extension}`;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  if (format === "svg") {
    download(svgBlob, "svg");
    return;
  }
  const image = new Image();
  const objectURL = URL.createObjectURL(svgBlob);
  image.onload = () => {
    const canvas = document.createElement("canvas");
    canvas.width = 1400;
    canvas.height = 470;
    const context = canvas.getContext("2d");
    if (!context) {
      URL.revokeObjectURL(objectURL);
      return;
    }
    context.fillStyle = styles.getPropertyValue("--panel").trim();
    context.fillRect(0, 0, canvas.width, canvas.height);
    context.drawImage(image, 0, 0, canvas.width, 440);
    context.fillStyle = styles.getPropertyValue("--muted").trim();
    context.font = "14px monospace";
    context.fillText(
      `Snapshot ${snapshotID} · ${filterSummary} · ${interval} · raw 0–5 rating scale`,
      24,
      460,
    );
    canvas.toBlob((blob) => {
      if (blob) download(blob, "png");
      URL.revokeObjectURL(objectURL);
    }, "image/png");
  };
  image.onerror = () => URL.revokeObjectURL(objectURL);
  image.src = objectURL;
}
function SignalChart({ rows, interval }: { rows: Row[]; interval: string }) {
  const points = rows
    .filter((row) => row.metric === "rating" && typeof row.value === "number")
    .slice(0, 36)
    .reverse();
  const width = 700,
    height = 220,
    padX = 30,
    padY = 24;
  const values = points.map((row) => Number(row.value));
  const min = Math.min(0, ...values),
    max = Math.max(5, ...values);
  const coords = points.map((row, i) => ({
    x:
      points.length < 2
        ? width / 2
        : padX + (i * (width - padX * 2)) / (points.length - 1),
    y:
      height -
      padY -
      ((Number(row.value) - min) / (max - min || 1)) * (height - padY * 2),
    row,
  }));
  const path = coords.map((p, i) => `${i ? "L" : "M"}${p.x},${p.y}`).join(" ");
  if (!points.length)
    return (
      <div className="empty-chart">
        <Activity size={19} />
        <span>No rating observations in this date range.</span>
      </div>
    );
  return (
    <div className="chart-wrap">
      <svg
        className="signal-chart"
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label="Daily mean recorded rating trend"
      >
        {[0, 1, 2, 3].map((i) => {
          const y = padY + (i * (height - padY * 2)) / 3;
          return (
            <g key={i}>
              <line
                x1={padX}
                x2={width - padX}
                y1={y}
                y2={y}
                className="chart-grid"
              />
              <text x="0" y={y + 4} className="chart-axis">
                {(5 - (i * 5) / 3).toFixed(1)}
              </text>
            </g>
          );
        })}
        <defs>
          <linearGradient id="rating-fill" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0%" stopColor="var(--mint)" stopOpacity=".24" />
            <stop offset="100%" stopColor="var(--mint)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path
          d={`${path} L${coords.at(-1)?.x},${height - padY} L${coords[0]?.x},${height - padY} Z`}
          fill="url(#rating-fill)"
        />
        <path
          d={path}
          fill="none"
          stroke="var(--mint)"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
        {coords.map((p) => (
          <circle
            key={String(p.row.date)}
            cx={p.x}
            cy={p.y}
            r="3.5"
            fill="var(--mint)"
            stroke="var(--panel)"
            strokeWidth="2"
          >
            <title>{`${String(p.row.date).slice(0, 10)}: ${Number(p.row.value).toFixed(2)} mean rating`}</title>
          </circle>
        ))}
        {points.length === 1 ||
        String(points[0]?.date ?? "").slice(0, 10) ===
          String(points.at(-1)?.date ?? "").slice(0, 10) ? (
          <text x={width / 2} y={height - 3} textAnchor="middle" className="chart-axis">
            {String(points[0]?.date ?? "").slice(0, 10)}
          </text>
        ) : (
          <>
            <text x={padX} y={height - 3} className="chart-axis">
              {String(points[0]?.date ?? "").slice(0, 10)}
            </text>
            <text
              x={width - padX}
              y={height - 3}
              textAnchor="end"
              className="chart-axis"
            >
              {String(points.at(-1)?.date ?? "").slice(0, 10)}
            </text>
          </>
        )}
      </svg>
      <div className="chart-legend">
        <span className="legend-dot" />
        Mean recorded rating <span className="legend-note">· {interval}</span>
      </div>
    </div>
  );
}

function Distribution({ rows }: { rows: Row[] }) {
  const max = Math.max(1, ...rows.map((row) => Number(row.rating_count ?? 0)));
  return (
    <div className="distribution-list">
      {[0, 1, 2, 3, 4, 5].map((rating) => {
        const count = Number(
          rows.find((row) => Number(row.rating) === rating)?.rating_count ?? 0,
        );
        return (
          <div className="distribution-row" key={rating}>
            <span>
              {rating}
              <span className="star"> ★</span>
            </span>
            <div className="distribution-track">
              <div style={{ width: `${(count / max) * 100}%` }} />
            </div>
            <span className="distribution-count">{formatNumber(count)}</span>
          </div>
        );
      })}
    </div>
  );
}

function ShelfChart({ rows, interval }: { rows: Row[]; interval: string }) {
  const grouped = new Map<string, number>();
  for (const row of rows)
    if (row.metric === "shelf_entry" && row.date)
      grouped.set(
        String(row.date).slice(0, 10),
        (grouped.get(String(row.date).slice(0, 10)) ?? 0) +
          Number(row.observation_count ?? 0),
      );
  const points = [...grouped].sort(([a], [b]) => a.localeCompare(b)).slice(-36);
  const max = Math.max(1, ...points.map(([, count]) => count));
  if (!points.length)
    return (
      <div className="empty-chart">
        <BookOpen size={18} />
        <span>No dated shelf entries in this window.</span>
      </div>
    );
  const width = 420,
    padLeft = 34,
    padRight = 10,
    plotW = width - padLeft - padRight;
  return (
    <div className="chart-wrap">
      <svg
        className="shelf-chart"
        viewBox={`0 0 ${width} 220`}
        role="img"
        aria-label="Daily reading log shelf entries"
      >
        {[0, 1, 2, 3].map((i) => {
          const y = 24 + i * 58;
          return (
            <g key={i}>
              <line x1={padLeft} x2={width - padRight} y1={y} y2={y} className="chart-grid" />
              <text x="0" y={y + 4} className="chart-axis">
                {Math.round((max * (3 - i)) / 3)}
              </text>
            </g>
          );
        })}
        {points.map(([date, count], i) => {
          const slot = plotW / points.length,
            barH = (count / max) * 174;
          return (
            <rect
              key={date}
              x={padLeft + i * slot + slot * 0.2}
              y={198 - barH}
              width={Math.max(2, slot * 0.6)}
              height={barH}
              rx="2"
              fill="var(--sand)"
            >
              <title>{`${date}: ${count} shelf entries`}</title>
            </rect>
          );
        })}
        {points.length === 1 || points[0]?.[0] === points.at(-1)?.[0] ? (
          <text x={width / 2} y="218" textAnchor="middle" className="chart-axis">
            {points[0]?.[0]}
          </text>
        ) : (
          <>
            <text x={padLeft} y="218" className="chart-axis">
              {points[0]?.[0]}
            </text>
            <text x={width - padRight} y="218" textAnchor="end" className="chart-axis">
              {points.at(-1)?.[0]}
            </text>
          </>
        )}
      </svg>
      <div className="chart-legend">
        <span className="legend-dot sand-dot" />
        Reading log entries <span className="legend-note">· {interval}</span>
      </div>
    </div>
  );
}

function aggregateRows(rows: Row[], interval: string): Row[] {
  if (interval === "day") return rows;
  const grouped = new Map<string, Row>();
  for (const row of rows) {
    const dateText = String(row.date ?? "").slice(0, 10);
    const date = new Date(`${dateText}T00:00:00Z`);
    if (!dateText || Number.isNaN(date.getTime())) continue;
    if (interval === "month") date.setUTCDate(1);
    if (interval === "week") {
      const delta = (date.getUTCDay() + 6) % 7;
      date.setUTCDate(date.getUTCDate() - delta);
    }
    const bucket = date.toISOString().slice(0, 10);
    const key = `${bucket}|${String(row.metric)}|${String(row.shelf ?? "")}`;
    const existing = grouped.get(key);
    const count = Number(row.observation_count ?? 0);
    const value = typeof row.value === "number" ? row.value : null;
    if (!existing)
      grouped.set(key, {
        ...row,
        date: bucket,
        observation_count: count,
        value_weighted_sum: value === null ? 0 : value * count,
      });
    else {
      existing.observation_count =
        Number(existing.observation_count ?? 0) + count;
      existing.value_weighted_sum =
        Number(existing.value_weighted_sum ?? 0) +
        (value === null ? 0 : value * count);
    }
  }
  const aggregated: Row[] = [...grouped.values()].map((row) => ({
    ...row,
    value:
      row.metric === "rating"
        ? Number(row.value_weighted_sum ?? 0) /
          Math.max(1, Number(row.observation_count ?? 0))
        : null,
  }));
  return aggregated.sort((a, b) =>
    String(b.date).localeCompare(String(a.date)),
  );
}

export default function App() {
  const [dark, setDark] = useState(
    () => localStorage.getItem("bookpulse-theme") !== "light",
  );
  const [panels, setPanels] = useStored("bookpulse-layout", defaults);
  const [panelOrder, setPanelOrder] = useState<Exclude<PanelKey, "works">[]>(
    () => {
      try {
        const saved = JSON.parse(
          localStorage.getItem("bookpulse-panel-order") ?? "null",
        ) as string[] | null;
        const valid = (saved ?? []).filter(
          (key): key is Exclude<PanelKey, "works"> =>
            ["signals", "shelves", "distribution"].includes(key),
        );
        return [
          ...new Set(valid),
          ...(["signals", "shelves", "distribution"] as const).filter(
            (key) => !valid.includes(key),
          ),
        ];
      } catch {
        return ["signals", "shelves", "distribution"];
      }
    },
  );
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [section, setSection] = useState("Overview");
  const [windowStart, windowEnd] = useMemo(initialWindow, []);
  const [startDate, setStartDate] = useState(windowStart);
  const [endDate, setEndDate] = useState(windowEnd);
  const [defaultRange, setDefaultRange] = useState(
    () => localStorage.getItem("bookpulse-default-range") ?? "all",
  );
  const [defaultInterval, setDefaultInterval] = useState(
    () =>
      new URLSearchParams(window.location.search).get("interval") ??
      localStorage.getItem("bookpulse-default-interval") ??
      "day",
  );
  const [signalCategory, setSignalCategory] = useState(
    () => localStorage.getItem("bookpulse-signal-category") ?? "all",
  );
  const [comparisonEnabled, setComparisonEnabled] = useState(
    () => localStorage.getItem("bookpulse-comparison-enabled") === "true",
  );
  const [comparisonPeriod, setComparisonPeriod] = useState(
    () => localStorage.getItem("bookpulse-comparison-period") ?? "previous_period",
  );
  const [shareCopied, setShareCopied] = useState(false);
  const [searchText, setSearchText] = useState("");
  const [selectedWorkID, setSelectedWorkID] = useState(() =>
    window.location.hash.startsWith("#work/")
      ? decodeURIComponent(window.location.hash.slice(6))
      : "",
  );
  const [workDetail, setWorkDetail] = useState<{
    summary: Row | null;
    activity: Row[];
    error: string;
    loading: boolean;
  } | null>(null);
  const [searchResults, setSearchResults] = useState<Row[]>([]);
  const [searchError, setSearchError] = useState("");
  const [data, setData] = useState<{
    overview: Row[];
    trends: Row[];
    works: Row[];
    distribution: Row[];
    snapshots: Snapshot[];
  } | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [paletteIndex, setPaletteIndex] = useState(0);
  const searchRef = useRef<HTMLInputElement>(null);
  const paletteRef = useRef<HTMLInputElement>(null);
  const filters: Filters = useMemo(
    () => ({
      ...(startDate ? { start_date: startDate } : {}),
      ...(endDate ? { end_date: endDate } : {}),
      limit: 500,
    }),
    [startDate, endDate],
  );

  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    localStorage.setItem("bookpulse-theme", dark ? "dark" : "light");
  }, [dark]);
  useEffect(() => {
    const url = new URL(window.location.href);
    for (const key of ["start_date", "end_date", "interval"])
      url.searchParams.delete(key);
    if (startDate) url.searchParams.set("start_date", startDate);
    if (endDate) url.searchParams.set("end_date", endDate);
    if (defaultInterval !== "day")
      url.searchParams.set("interval", defaultInterval);
    window.history.replaceState(
      null,
      "",
      `${url.pathname}${url.search}${url.hash}`,
    );
  }, [startDate, endDate, defaultInterval]);
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen((open) => !open);
        setPaletteIndex(0);
      }
      if (event.key === "Escape") {
        setPaletteOpen(false);
        setSearchText("");
        searchRef.current?.blur();
      }
    };
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);
  useEffect(() => {
    if (paletteOpen) {
      window.setTimeout(() => paletteRef.current?.focus(), 0);
    }
  }, [paletteOpen]);
  const load = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true);
      setError("");
      try {
        const [overview, trends, works, distribution, snapshots] =
          await Promise.all([
            api.overview({ ...filters, sort: "date" }, signal),
            api.trends({ ...filters, sort: "date_desc", limit: 500 }, signal),
            api.works({ ...filters, limit: 500, sort: "rating_count" }, signal),
            apiGet<Row[]>(
              "/api/v1/ratings/distribution",
              { limit: 6, sort: "rating" },
              signal,
            ),
            apiGet<Snapshot[]>("/api/v1/snapshots", { limit: 20 }, signal),
          ]);
        setData({
          overview: overview.data as Row[],
          trends: trends.data as Row[],
          works: works.data as Row[],
          distribution: distribution.data,
          snapshots: snapshots.data,
        });
        setLastUpdated(new Date());
      } catch (e) {
        if (!(e instanceof DOMException && e.name === "AbortError"))
          setError(
            e instanceof Error
              ? e.message
              : "Unable to load the analytical dataset.",
          );
      } finally {
        setLoading(false);
      }
    },
    [filters],
  );
  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);
  useEffect(() => {
    if (!searchText.trim()) {
      setSearchResults([]);
      setSearchError("");
      return;
    }
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      api
        .search(searchText.trim(), { limit: 6 }, controller.signal)
        .then((result) => {
          setSearchResults(result.data as Row[]);
          setSearchError("");
        })
        .catch((e) => {
          if (!(e instanceof DOMException && e.name === "AbortError")) {
            setSearchResults([]);
            setSearchError(
              e instanceof Error ? e.message : "Search unavailable",
            );
          }
        });
    }, 220);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [searchText]);
  useEffect(() => {
    if (!selectedWorkID) {
      setWorkDetail(null);
      return;
    }
    const controller = new AbortController();
    setWorkDetail({ summary: null, activity: [], error: "", loading: true });
    Promise.all([
      api.work(selectedWorkID, { limit: 1 }, controller.signal),
      api.workActivity(
        selectedWorkID,
        { limit: 100, sort: "date_desc" },
        controller.signal,
      ),
    ])
      .then(([summary, activity]) =>
        setWorkDetail({
          summary: (summary.data[0] as Row | undefined) ?? null,
          activity: activity.data as Row[],
          error: "",
          loading: false,
        }),
      )
      .catch((e) => {
        if (!(e instanceof DOMException && e.name === "AbortError"))
          setWorkDetail({
            summary: null,
            activity: [],
            error:
              e instanceof Error
                ? e.message
                : "Work details could not be loaded.",
            loading: false,
          });
      });
    return () => controller.abort();
  }, [selectedWorkID]);
  useEffect(() => {
    if (!selectedWorkID) return;
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") closeWork();
    };
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [selectedWorkID]);

  const rows = data?.overview ?? [];
  const trends = data?.trends ?? [];
  const chartRows = aggregateRows(trends, defaultInterval);
  const ratingRows = rows.filter((row) => row.metric === "rating");
  const ratingEvents = ratingRows.reduce(
    (sum, row) => sum + Number(row.observation_count ?? 0),
    0,
  );
  const shelfEvents = rows
    .filter((row) => row.metric === "shelf_entry")
    .reduce((sum, row) => sum + Number(row.observation_count ?? 0), 0);
  const ratingMean = ratingRows.length
    ? ratingRows.reduce(
        (sum, row) =>
          sum + Number(row.value ?? 0) * Number(row.observation_count ?? 0),
        0,
      ) / Math.max(1, ratingEvents)
    : null;
  const sample =
    data?.snapshots.find(
      (s) => s.snapshot_id === data?.overview[0]?.snapshot_id,
    )?.sample_prefix ?? Boolean(data?.snapshots[0]?.sample_prefix);
  const togglePanel = (key: PanelKey) =>
    setPanels({ ...panels, [key]: !panels[key] });
  const openWork = (id: unknown) => {
    const workID = String(id ?? "");
    setSelectedWorkID(workID);
    window.history.replaceState(
      null,
      "",
      `${window.location.pathname}${window.location.search}#work/${encodeURIComponent(workID)}`,
    );
    setSearchText("");
  };
  const closeWork = () => {
    setSelectedWorkID("");
    window.history.replaceState(
      null,
      "",
      `${window.location.pathname}${window.location.search}`,
    );
  };
  const movePanel = (key: Exclude<PanelKey, "works">, delta: number) => {
    const order = [...panelOrder];
    const index = order.indexOf(key);
    const next = index + delta;
    if (next < 0 || next >= order.length) return;
    [order[index], order[next]] = [order[next], order[index]];
    setPanelOrder(order);
    localStorage.setItem("bookpulse-panel-order", JSON.stringify(order));
  };
  const nav = [
    { label: "Overview", icon: LayoutDashboard },
    { label: "Trends", icon: TrendingUp },
    { label: "Works", icon: BookOpen },
    { label: "Data quality", icon: Database },
  ];

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a href="#top" className="brand">
          <span className="brand-mark">
            <BookOpen size={18} />
          </span>
          <span>
            <strong>margin</strong>
            <small>BOOK INTEREST OBSERVATORY</small>
          </span>
        </a>
        <div className="workspace-label">RESEARCH WORKSPACE</div>
        <nav aria-label="Primary navigation">
          {nav.map((item) => (
            <button
              key={item.label}
              className={`nav-item ${section === item.label ? "active" : ""}`}
              onClick={() => {
                setSection(item.label);
                if (item.label === "Works")
                  document
                    .getElementById("works")
                    ?.scrollIntoView({ behavior: "smooth" });
                if (item.label === "Data quality")
                  document
                    .getElementById("quality")
                    ?.scrollIntoView({ behavior: "smooth" });
                if (item.label === "Trends")
                  document
                    .getElementById("signals")
                    ?.scrollIntoView({ behavior: "smooth" });
              }}
            >
              <item.icon size={17} strokeWidth={1.8} />
              <span>{item.label}</span>
              {item.label === "Overview" && (
                <span className="nav-count">01</span>
              )}
            </button>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="source-card">
            <div className="source-top">
              <span className="status-pulse" />
              SOURCE STATUS
            </div>
            <strong>Open Library</strong>
            <small>Ratings + reading log</small>
            <div className="source-rule" />
            <span className="source-meta">Monthly public data dump</span>
          </div>
          <a
            className="sidebar-link"
            href="https://openlibrary.org/developers/dumps"
            target="_blank"
            rel="noreferrer"
          >
            Data source <ExternalLink size={13} />
          </a>
          <div className="sidebar-foot">
            RESEARCH BUILD <span>v0.1</span>
          </div>
        </div>
      </aside>

      <main className="main-content" id="top">
        <header className="topbar">
          <div className="breadcrumb">
            Observatory <span>/</span> <strong>{section}</strong>
          </div>
          <div className="top-actions">
            <div className="search-box">
              <Search size={16} />
              <input
                ref={searchRef}
                value={searchText}
                onChange={(e) => setSearchText(e.target.value)}
                placeholder="Search work IDs…"
                aria-label="Search works by Open Library ID"
              />
              <kbd>
                <Command size={11} /> K
              </kbd>
              {searchText && (
                <button
                  className="search-clear"
                  aria-label="Clear search"
                  onClick={() => setSearchText("")}
                >
                  <X size={14} />
                </button>
              )}
              {searchText && (
                <div className="search-results">
                  {searchError ? (
                    <p>{searchError}</p>
                  ) : searchResults.length ? (
                    searchResults.map((row, i) => (
                      <button
                        className="search-result"
                        key={`${row.work_id}-${i}`}
                        onClick={() => openWork(row.work_id)}
                      >
                        <BookOpen size={15} />
                        <span>
                          <strong>{String(row.work_id ?? "Work")}</strong>
                          <small>Open local signal details</small>
                        </span>
                        <ExternalLink size={13} />
                      </button>
                    ))
                  ) : (
                    <p>
                      {loading
                        ? "Searching local index…"
                        : "No matching work identifiers."}
                    </p>
                  )}
                </div>
              )}
            </div>
            <button
              className="icon-button"
              onClick={() => setDark(!dark)}
              aria-label={
                dark ? "Switch to light theme" : "Switch to dark theme"
              }
            >
              {dark ? <Sun size={17} /> : <Moon size={17} />}
            </button>
            <button
              className={`icon-button ${settingsOpen ? "selected" : ""}`}
              onClick={() => setSettingsOpen(!settingsOpen)}
              aria-label="Customize dashboard"
            >
              <Settings2 size={17} />
            </button>
          </div>
        </header>

        <div className="page-wrap">
          {settingsOpen && (
            <section
              className="settings-panel"
              aria-label="Dashboard layout settings"
            >
              <div>
                <strong>Dashboard layout</strong>
                <small>
                  Visibility, chart order, date, and aggregation defaults are
                  saved in this browser.
                </small>
              </div>
              {(
                ["signals", "shelves", "distribution", "works"] as PanelKey[]
              ).map((key) => (
                <div className="setting-row" key={key}>
                  <button
                    className="setting-toggle"
                    onClick={() => togglePanel(key)}
                  >
                    {panels[key] ? <Eye size={15} /> : <EyeOff size={15} />}
                    {key === "signals"
                      ? "Rating trend"
                      : key === "shelves"
                        ? "Reading log activity"
                        : key === "works"
                          ? "Leading works"
                          : "Rating distribution"}
                    <span>{panels[key] ? "Shown" : "Hidden"}</span>
                  </button>
                  {key !== "works" && (
                    <div className="setting-moves">
                      <button
                        onClick={() => movePanel(key, -1)}
                        aria-label={`Move ${key} panel up`}
                        disabled={panelOrder.indexOf(key) === 0}
                      >
                        <ArrowUp size={13} />
                      </button>
                      <button
                        onClick={() => movePanel(key, 1)}
                        aria-label={`Move ${key} panel down`}
                        disabled={
                          panelOrder.indexOf(key) === panelOrder.length - 1
                        }
                      >
                        <ArrowDown size={13} />
                      </button>
                    </div>
                  )}
                </div>
              ))}
              <label className="range-preference">
                Default date range
                <select
                  value={defaultRange}
                  onChange={(event) => {
                    const range = event.target.value;
                    setDefaultRange(range);
                    localStorage.setItem("bookpulse-default-range", range);
                    const [start, end] = presetWindow(range);
                    setStartDate(start);
                    setEndDate(end);
                  }}
                >
                  <option value="all">All available dates</option>
                  <option value="30d">Last 30 days</option>
                  <option value="90d">Last 90 days</option>
                  <option value="ytd">Year to date</option>
                </select>
              </label>
              <label className="range-preference">
                Default chart interval
                <select
                  value={defaultInterval}
                  onChange={(event) => {
                    setDefaultInterval(event.target.value);
                    localStorage.setItem(
                      "bookpulse-default-interval",
                      event.target.value,
                    );
                  }}
                >
                  <option value="day">Daily</option>
                  <option value="week">Weekly</option>
                  <option value="month">Monthly</option>
                </select>
              </label>
              <label className="range-preference">
                Preferred signal category
                <select
                  value={signalCategory}
                  onChange={(event) => {
                    const next = event.target.value;
                    setSignalCategory(next);
                    localStorage.setItem("bookpulse-signal-category", next);
                  }}
                >
                  <option value="all">All signals</option>
                  <option value="rating">Ratings only</option>
                  <option value="shelf_entry">Reading-log shelves only</option>
                </select>
              </label>
              <label className="range-preference">
                <span>
                  <input
                    type="checkbox"
                    checked={comparisonEnabled}
                    onChange={(event) => {
                      const next = event.target.checked;
                      setComparisonEnabled(next);
                      localStorage.setItem(
                        "bookpulse-comparison-enabled",
                        String(next),
                      );
                    }}
                  />{" "}
                  Enable comparison period
                </span>
                {comparisonEnabled && (
                  <select
                    value={comparisonPeriod}
                    onChange={(event) => {
                      const next = event.target.value;
                      setComparisonPeriod(next);
                      localStorage.setItem("bookpulse-comparison-period", next);
                    }}
                  >
                    <option value="previous_period">Previous period</option>
                    <option value="year_over_year">Year over year</option>
                  </select>
                )}
              </label>
              <button
                className="restore-button"
                onClick={() => {
                  setPanels(defaults);
                  setDefaultRange("all");
                  setDefaultInterval("day");
                  setSignalCategory("all");
                  setComparisonEnabled(false);
                  setComparisonPeriod("previous_period");
                  setStartDate("");
                  setEndDate("");
                  setPanelOrder(["signals", "shelves", "distribution"]);
                  localStorage.removeItem("bookpulse-layout");
                  localStorage.removeItem("bookpulse-default-range");
                  localStorage.removeItem("bookpulse-default-interval");
                  localStorage.removeItem("bookpulse-signal-category");
                  localStorage.removeItem("bookpulse-comparison-enabled");
                  localStorage.removeItem("bookpulse-comparison-period");
                  localStorage.removeItem("bookpulse-panel-order");
                }}
              >
                Restore default layout
              </button>
            </section>
          )}
          <section className="page-heading">
            <div>
              <div className="eyebrow">
                <span className="eyebrow-line" /> LITERARY SIGNALS · OPEN
                LIBRARY
              </div>
              <h1>Interest, in the margins.</h1>
              <p className="heading-copy">
                A closer look at how readers record the books they rate and
                shelve.
              </p>
            </div>
            <div className="heading-meta">
              <span className="live-indicator">
                <span /> DATASET CONNECTED
              </span>
              <span className="updated">
                Updated{" "}
                {lastUpdated
                  ? lastUpdated.toLocaleTimeString([], {
                      hour: "2-digit",
                      minute: "2-digit",
                    })
                  : "—"}
              </span>
            </div>
          </section>

          {sample && (
            <div className="sample-banner">
              <div className="sample-icon">i</div>
              <div>
                <strong>Preview data · not representative</strong>
                <span>
                  This is a prefix sample used to validate the pipeline. Counts
                  and trends do not estimate Open Library activity.
                </span>
              </div>
              <button
                onClick={() =>
                  document
                    .getElementById("quality")
                    ?.scrollIntoView({ behavior: "smooth" })
                }
              >
                About the data <ArrowUpRight size={14} />
              </button>
            </div>
          )}
          {error && (
            <div className="error-banner">
              <Database size={18} />
              <div>
                <strong>Dataset unavailable</strong>
                <span>
                  {error}. Start the API and make sure a warehouse is published.
                </span>
              </div>
              <button onClick={() => void load()}>Retry</button>
            </div>
          )}

          <section className="filter-row">
            <div className="range-title">
              <span className="range-dot" /> OBSERVATION WINDOW
            </div>
            <label>
              From
              <input
                type="date"
                value={startDate}
                onChange={(e) => setStartDate(e.target.value)}
              />
            </label>
            <span className="date-separator">—</span>
            <label>
              To
              <input
                type="date"
                value={endDate}
                onChange={(e) => setEndDate(e.target.value)}
              />
            </label>
            <button
              className="filter-reset"
              onClick={() => {
                setStartDate("");
                setEndDate("");
              }}
            >
              Reset range
            </button>
            <div className="filter-spacer" />
            <button
              className="export-button"
              onClick={() => {
                const q = new URLSearchParams({
                  ...(startDate ? { start_date: startDate } : {}),
                  ...(endDate ? { end_date: endDate } : {}),
                  limit: "500",
                  format: "csv",
                });
                window.open(
                  `${(import.meta as ImportMeta & { env?: Record<string, string> }).env?.VITE_API_URL ?? "http://localhost:8080"}/api/v1/export?${q}`,
                  "_blank",
                  "noopener",
                );
              }}
            >
              <Download size={15} /> Export CSV
            </button>
            <button
              className="export-button"
              onClick={() => {
                const q = new URLSearchParams({
                  ...(startDate ? { start_date: startDate } : {}),
                  ...(endDate ? { end_date: endDate } : {}),
                  limit: "500",
                  format: "json",
                });
                window.open(
                  `${(import.meta as ImportMeta & { env?: Record<string, string> }).env?.VITE_API_URL ?? "http://localhost:8080"}/api/v1/export?${q}`,
                  "_blank",
                  "noopener",
                );
              }}
            >
              <Download size={15} /> Export JSON
            </button>
            <button
              className="export-button share-button"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(window.location.href);
                  setShareCopied(true);
                  window.setTimeout(() => setShareCopied(false), 1800);
                } catch {
                  setError(
                    "Clipboard access is unavailable. Copy the current URL from your browser address bar.",
                  );
                }
              }}
            >
              <Link2 size={14} /> {shareCopied ? "Copied" : "Share"}
            </button>
          </section>

          <section className="metric-grid" aria-label="Summary metrics">
            <article className="metric-card">
              <div className="metric-label">
                RATING OBSERVATIONS <span className="metric-mark mint">R</span>
              </div>
              <div className="metric-value">
                {loading ? (
                  <LoaderCircle className="spin" size={22} />
                ) : (
                  formatNumber(ratingEvents)
                )}
              </div>
              <div className="metric-foot">
                <span className="foot-mark">
                  <Activity size={13} />
                </span>
                Recorded ratings in selected window
              </div>
            </article>
            <article className="metric-card">
              <div className="metric-label">
                READING LOG ENTRIES <span className="metric-mark sand">S</span>
              </div>
              <div className="metric-value">
                {loading ? (
                  <LoaderCircle className="spin" size={22} />
                ) : (
                  formatNumber(shelfEvents)
                )}
              </div>
              <div className="metric-foot">
                <span className="foot-mark sand-text">
                  <BookOpen size={13} />
                </span>
                Dated shelf memberships
              </div>
            </article>
            <article className="metric-card">
              <div className="metric-label">
                WEIGHTED MEAN RATING{" "}
                <span className="metric-mark violet">μ</span>
              </div>
              <div className="metric-value">
                {loading ? (
                  <LoaderCircle className="spin" size={22} />
                ) : ratingMean === null ? (
                  "—"
                ) : (
                  ratingMean.toFixed(2)
                )}
                <small className="out-of">/ 5</small>
              </div>
              <div className="metric-foot">
                <span className="foot-mark violet-text">
                  <TrendingUp size={13} />
                </span>
                Weighted by rating observations
              </div>
            </article>
            <article className="metric-card">
              <div className="metric-label">
                WORKS IN SIGNALS <span className="metric-mark blue">W</span>
              </div>
              <div className="metric-value">
                {loading ? (
                  <LoaderCircle className="spin" size={22} />
                ) : (
                  `${formatNumber(data?.works.length ?? 0)}${(data?.works.length ?? 0) === 500 ? "+" : ""}`
                )}
              </div>
              <div className="metric-foot">
                <span className="foot-mark blue-text">
                  <BookOpen size={13} />
                </span>
                {(data?.works.length ?? 0) === 500
                  ? "At least 500 ranked work IDs"
                  : "Ranked work identifiers"}
              </div>
            </article>
          </section>

          <div className="section-kicker">
            <span>01</span> OBSERVED ACTIVITY <span className="kicker-line" />
            <span className="kicker-period">
              {defaultInterval.toUpperCase()} · SOURCE RECORDS
            </span>
          </div>
          <div className="content-grid">
            {panels.signals && (
              <section
                className="panel chart-panel"
                id="signals"
                style={{ order: panelOrder.indexOf("signals") }}
              >
                <div className="panel-header">
                  <div>
                    <h2>Rating signal</h2>
                    <p>Mean of recorded ratings by date</p>
                  </div>
                  <div className="chart-actions">
                    <button
                      className="chart-export"
                      onClick={() =>
                        exportChart(
                          "svg",
                          String(rows[0]?.snapshot_id ?? "unknown"),
                          `${startDate || "all dates"} to ${endDate || "latest"}`,
                          defaultInterval,
                        )
                      }
                      disabled={loading}
                      title="Download chart as SVG"
                    >
                      SVG
                    </button>
                    <button
                      className="chart-export"
                      onClick={() =>
                        exportChart(
                          "png",
                          String(rows[0]?.snapshot_id ?? "unknown"),
                          `${startDate || "all dates"} to ${endDate || "latest"}`,
                          defaultInterval,
                        )
                      }
                      disabled={loading}
                      title="Download chart as PNG"
                    >
                      PNG
                    </button>
                  </div>
                </div>
                {loading ? (
                  <div className="loading-chart">
                    <LoaderCircle className="spin" />
                  </div>
                ) : (
                  <SignalChart rows={chartRows} interval={defaultInterval} />
                )}
              </section>
            )}
            {panels.shelves && (
              <section
                className="panel chart-panel"
                style={{ order: panelOrder.indexOf("shelves") }}
              >
                <div className="panel-header">
                  <div>
                    <h2>Reading log activity</h2>
                    <p>Dated shelf entries by date</p>
                  </div>
                  <span className="panel-tag">SEPARATE SIGNAL</span>
                </div>
                {loading ? (
                  <div className="loading-chart">
                    <LoaderCircle className="spin" />
                  </div>
                ) : (
                  <ShelfChart rows={chartRows} interval={defaultInterval} />
                )}
              </section>
            )}
            {panels.distribution && (
              <section
                className="panel distribution-panel"
                style={{ order: panelOrder.indexOf("distribution") }}
              >
                <div className="panel-header">
                  <div>
                    <h2>Rating distribution</h2>
                    <p>Observed rating records</p>
                  </div>
                  <span className="panel-tag">0—5 SCALE</span>
                </div>
                {loading ? (
                  <div className="loading-chart">
                    <LoaderCircle className="spin" />
                  </div>
                ) : (
                  <Distribution rows={data?.distribution ?? []} />
                )}
                <div className="panel-note">
                  <span className="note-line" />
                  Frequency reflects rows in this snapshot.
                </div>
              </section>
            )}
          </div>

          {panels.works && (
            <section className="panel works-panel" id="works">
              <div className="panel-header works-header">
                <div>
                  <div className="works-title">
                    <span className="section-number">02</span>
                    <h2>Works with recorded signals</h2>
                  </div>
                  <p>
                    Ranked by rating observations in the selected window ·
                    catalog metadata unavailable
                  </p>
                </div>
                <span className="panel-tag">TOP OBSERVED</span>
              </div>
              <div className="table-scroll">
                <table>
                  <thead>
                    <tr>
                      <th>RANK</th>
                      <th>OPEN LIBRARY WORK ID</th>
                      <th>RATING OBSERVATIONS</th>
                      <th>MEAN RATING</th>
                      <th>SHELF ENTRIES</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {loading ? (
                      <tr>
                        <td colSpan={6} className="table-empty">
                          <LoaderCircle className="spin" size={18} /> Loading
                          work signals…
                        </td>
                      </tr>
                    ) : data?.works.length ? (
                      data.works.slice(0, 8).map((row, i) => (
                        <tr key={String(row.work_id ?? i)}>
                          <td>
                            <span className="rank">
                              {String(i + 1).padStart(2, "0")}
                            </span>
                          </td>
                          <td>
                            <button
                              className="work-id"
                              onClick={() => openWork(row.work_id)}
                            >
                              <BookOpen size={15} />
                              {String(row.work_id ?? "Unknown")}
                            </button>
                          </td>
                          <td>{formatNumber(Number(row.rating_count ?? 0))}</td>
                          <td>
                            <span className="rating-pill">
                              {row.rating_mean == null
                                ? "—"
                                : Number(row.rating_mean).toFixed(2)}
                            </span>
                          </td>
                          <td>{formatNumber(Number(row.shelf_count ?? 0))}</td>
                          <td>
                            <a
                              className="row-link"
                              href={workURL(row.work_id)}
                              target="_blank"
                              rel="noreferrer"
                              aria-label="Open work in Open Library"
                            >
                              <ExternalLink size={14} />
                            </a>
                          </td>
                        </tr>
                      ))
                    ) : (
                      <tr>
                        <td colSpan={6} className="table-empty">
                          No works match the selected dataset.
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
              <div className="table-footer">
                <span>
                  Identifiers link to Open Library. Titles and authors are not
                  part of the imported signal files.
                </span>
                <button
                  onClick={() => {
                    setSection("Works");
                    document
                      .getElementById("works")
                      ?.scrollIntoView({ behavior: "smooth" });
                  }}
                >
                  Browse observed works <ArrowUpRight size={14} />
                </button>
              </div>
            </section>
          )}

          <section className="quality-section" id="quality">
            <div className="section-kicker">
              <span>03</span> DATA PROVENANCE <span className="kicker-line" />
              <span className="kicker-period">TRANSPARENCY</span>
            </div>
            <div className="quality-grid">
              <article className="quality-card">
                <div className="quality-icon">
                  <Database size={17} />
                </div>
                <div>
                  <span className="quality-label">SOURCE COLLECTION</span>
                  <strong>Open Library public dumps</strong>
                  <p>
                    Monthly rating observations and dated reading-log shelf
                    entries.
                  </p>
                </div>
                <Check className="quality-check" size={16} />
              </article>
              <article className="quality-card">
                <div className="quality-icon amber">
                  <Activity size={17} />
                </div>
                <div>
                  <span className="quality-label">SAMPLE STATUS</span>
                  <strong>
                    {sample ? "Prefix preview" : "Complete source import"}
                  </strong>
                  <p>
                    {sample
                      ? "Ordered prefix; not representative and not suitable for population estimates."
                      : "Full signal dumps imported. Source dates still do not identify distinct readers."}
                  </p>
                </div>
                <span
                  className={`quality-state ${sample ? "preview" : "complete"}`}
                >
                  {sample ? "PREVIEW" : "FULL"}
                </span>
              </article>
              <article className="quality-card">
                <div className="quality-icon violet-bg">
                  <BookOpen size={17} />
                </div>
                <div>
                  <span className="quality-label">CATALOG ENRICHMENT</span>
                  <strong>Titles & subjects unavailable</strong>
                  <p>
                    No works, editions, authors, or subject catalog dump has
                    been imported.
                  </p>
                </div>
                <span className="quality-state pending">PENDING</span>
              </article>
            </div>
          </section>

          <footer className="page-footer">
            <span>© 2026 MARGIN OBSERVATORY</span>
            <span>
              Independent literary data research <i>·</i> Open Library source
              attribution
            </span>
            <a
              href="https://openlibrary.org/developers/dumps"
              target="_blank"
              rel="noreferrer"
            >
              Source documentation <ExternalLink size={12} />
            </a>
          </footer>
        </div>
        {selectedWorkID && (
          <div className="modal-backdrop" onClick={closeWork}>
            <section
              className="work-modal"
              role="dialog"
              aria-modal="true"
              aria-labelledby="work-modal-title"
              onClick={(event) => event.stopPropagation()}
            >
              <header>
                <div>
                  <span className="eyebrow">
                    <span className="eyebrow-line" /> WORK SIGNAL DETAIL
                  </span>
                  <h2 id="work-modal-title">{selectedWorkID}</h2>
                  <p>Catalog title and author metadata were not imported.</p>
                </div>
                <button
                  className="icon-button"
                  aria-label="Close work details"
                  onClick={closeWork}
                >
                  <X size={17} />
                </button>
              </header>
              {workDetail?.loading ? (
                <div className="modal-loading">
                  <LoaderCircle className="spin" /> Loading local work signals
                </div>
              ) : workDetail?.error ? (
                <div className="modal-error">{workDetail.error}</div>
              ) : (
                <>
                  <div className="work-detail-metrics">
                    <article>
                      <span>RATING OBSERVATIONS</span>
                      <strong>
                        {formatNumber(
                          Number(workDetail?.summary?.rating_count ?? 0),
                        )}
                      </strong>
                    </article>
                    <article>
                      <span>MEAN RATING</span>
                      <strong>
                        {workDetail?.summary?.rating_mean == null
                          ? "—"
                          : Number(workDetail.summary.rating_mean).toFixed(2)}
                        <small> / 5</small>
                      </strong>
                    </article>
                    <article>
                      <span>SHELF ENTRIES</span>
                      <strong>
                        {formatNumber(
                          Number(workDetail?.summary?.shelf_count ?? 0),
                        )}
                      </strong>
                    </article>
                  </div>
                  <h3>Recent dated signal records</h3>
                  <div className="modal-table">
                    <table>
                      <thead>
                        <tr>
                          <th>DATE</th>
                          <th>SIGNAL</th>
                          <th>OBSERVATIONS</th>
                          <th>MEAN RATING</th>
                        </tr>
                      </thead>
                      <tbody>
                        {workDetail?.activity.slice(0, 10).map((row, i) => (
                          <tr key={`${row.date}-${row.metric}-${i}`}>
                            <td>{String(row.date ?? "—").slice(0, 10)}</td>
                            <td>
                              {row.metric === "shelf_entry"
                                ? `Shelf · ${String(row.shelf ?? "")}`
                                : "Rating"}
                            </td>
                            <td>
                              {formatNumber(Number(row.observation_count ?? 0))}
                            </td>
                            <td>
                              {row.value == null
                                ? "—"
                                : Number(row.value).toFixed(2)}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <div className="modal-footer">
                    <span>Signal records are not unique-reader counts.</span>
                    <a
                      href={workURL(selectedWorkID)}
                      target="_blank"
                      rel="noreferrer"
                    >
                      Open catalog record <ExternalLink size={13} />
                    </a>
                  </div>
                </>
              )}
            </section>
          </div>
        )}
        {paletteOpen && (() => {
          const query = searchText.trim().toLowerCase();
          const fuzzy = (text: string) => {
            if (!query) return true;
            const target = text.toLowerCase();
            if (target.includes(query)) return true;
            let qi = 0;
            for (let i = 0; i < target.length && qi < query.length; i++) {
              if (target[i] === query[qi]) qi++;
            }
            return qi === query.length;
          };
          type PaletteItem = {
            id: string;
            category: string;
            label: string;
            hint: string;
            onSelect: () => void;
          };
          const navItems: PaletteItem[] = [
            { id: "nav-overview", category: "Navigation", label: "Overview", hint: "Dashboard summary", onSelect: () => setSection("Overview") },
            { id: "nav-trends", category: "Navigation", label: "Trends", hint: "Historical signals", onSelect: () => setSection("Trends") },
            { id: "nav-works", category: "Navigation", label: "Works", hint: "Ranked works table", onSelect: () => { setSection("Works"); document.getElementById("works")?.scrollIntoView({ behavior: "smooth" }); } },
            { id: "nav-quality", category: "Navigation", label: "Data quality", hint: "Provenance & health", onSelect: () => { setSection("Data quality"); document.getElementById("quality")?.scrollIntoView({ behavior: "smooth" }); } },
            { id: "act-layout", category: "Actions", label: "Customize layout", hint: "Toggle panels & preferences", onSelect: () => setSettingsOpen((v) => !v) },
            { id: "act-theme", category: "Actions", label: dark ? "Switch to light theme" : "Switch to dark theme", hint: "Appearance", onSelect: () => setDark((v) => !v) },
          ].filter((item) => fuzzy(`${item.label} ${item.hint} ${item.category}`));

          const entityItems: PaletteItem[] = searchResults.map((row, idx) => {
            const metric = String(row.metric ?? "work");
            const category = metric === "subject" ? "Subjects" : metric === "author" ? "Authors" : "Works";
            const id = String(row.work_id ?? row.subject_id ?? row.search_text ?? `item-${idx}`);
            return {
              id: `entity-${category}-${id}-${idx}`,
              category,
              label: String(row.search_text ?? id),
              hint: id,
              onSelect: () => {
                if (row.work_id) openWork(row.work_id);
              },
            };
          });

          const allItems = [...entityItems, ...navItems];
          const clampedIndex = allItems.length ? Math.min(paletteIndex, allItems.length - 1) : 0;
          const categories = Array.from(new Set(allItems.map((item) => item.category)));

          return (
            <div
              className="palette-backdrop"
              role="dialog"
              aria-modal="true"
              aria-label="Command palette"
              onClick={() => setPaletteOpen(false)}
            >
              <div className="palette-modal" onClick={(e) => e.stopPropagation()}>
                <div className="palette-input-row">
                  <Search size={16} />
                  <input
                    ref={paletteRef}
                    value={searchText}
                    onChange={(e) => {
                      setSearchText(e.target.value);
                      setPaletteIndex(0);
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "ArrowDown") {
                        e.preventDefault();
                        setPaletteIndex((i) => (allItems.length ? (i + 1) % allItems.length : 0));
                      } else if (e.key === "ArrowUp") {
                        e.preventDefault();
                        setPaletteIndex((i) => (allItems.length ? (i - 1 + allItems.length) % allItems.length : 0));
                      } else if (e.key === "Enter" && allItems[clampedIndex]) {
                        e.preventDefault();
                        allItems[clampedIndex].onSelect();
                        setPaletteOpen(false);
                      }
                    }}
                    placeholder="Search works, authors, subjects, or jump to a view…"
                    aria-label="Command palette search"
                  />
                  <kbd>ESC</kbd>
                </div>
                <div className="palette-list">
                  {allItems.length === 0 ? (
                    <div className="palette-empty">
                      {searchError || "No matching works, subjects, or commands."}
                    </div>
                  ) : (
                    categories.map((cat) => (
                      <div className="palette-group" key={cat}>
                        <div className="palette-group-title">{cat}</div>
                        {allItems
                          .filter((item) => item.category === cat)
                          .map((item) => {
                            const idx = allItems.indexOf(item);
                            return (
                              <button
                                key={item.id}
                                className={`palette-item ${idx === clampedIndex ? "active" : ""}`}
                                onMouseEnter={() => setPaletteIndex(idx)}
                                onClick={() => {
                                  item.onSelect();
                                  setPaletteOpen(false);
                                }}
                              >
                                <span>{item.label}</span>
                                <small>{item.hint}</small>
                              </button>
                            );
                          })}
                      </div>
                    ))
                  )}
                </div>
              </div>
            </div>
          );
        })()}
      </main>
    </div>
  );
}
