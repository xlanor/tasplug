import { type KeyboardEvent, type PointerEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { plain } from "./format";

const edge = { top: 10, right: 16, bottom: 26, left: 44 };

export interface Point {
  at: number;
  value: number;
  title: string;
  detail: string;
}

interface ChartProps {
  points: Point[];
  height: number;
  label: string;
  tick: (at: number) => string;
  least: number;
}

interface Scale {
  width: number;
  height: number;
  y: (value: number) => number;
}

function useWidth() {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!box.current) return;
    const observer = new ResizeObserver(([entry]) => entry && setWidth(entry.contentRect.width));
    observer.observe(box.current);
    return () => observer.disconnect();
  }, []);
  return { box, width };
}

function niceTicks(highest: number) {
  const rough = (highest || 1) / 4;
  const magnitude = 10 ** Math.floor(Math.log10(rough));
  const step = ([1, 2, 5, 10].find((s) => s * magnitude >= rough) ?? 10) * magnitude;
  const count = Math.ceil((highest || 1) / step);
  return Array.from({ length: count + 1 }, (_, i) => i * step);
}

interface Mark {
  at: number;
  offset: number;
}

const marksThatFit = (inner: number) => Math.max(2, Math.floor(inner / 76));

const minute = 60;
const hour = 60 * minute;
const day = 24 * hour;
const steps = [1, 2, 5, 10, 15, 30].map((n) => n * minute).concat([1, 2, 3, 6, 12].map((n) => n * hour), [1, 2, 7, 14, 30].map((n) => n * day));

function roundTimes(from: number, to: number, most: number) {
  const step = steps.find((size) => (to - from) / size <= most) ?? 30 * day;
  const midnight = new Date(from * 1000);
  midnight.setHours(0, 0, 0, 0);
  const times: number[] = [];
  for (let i = 0; ; i++) {
    const next = new Date(midnight);
    if (step >= day) next.setDate(next.getDate() + (i * step) / day);
    else next.setMinutes((i * step) / minute);
    const at = next.getTime() / 1000;
    if (at > to) return times;
    if (at >= from) times.push(at);
  }
}

interface FrameProps extends ChartProps {
  x: (point: Point, inner: number) => number;
  marks: (inner: number) => Mark[];
  children: (scale: Scale, active: number | null) => ReactNode;
}

function Frame({ points, height, label, tick, least, x, marks, children }: FrameProps) {
  const { box, width } = useWidth();
  const [active, setActive] = useState<number | null>(null);
  const inner = Math.max(0, width - edge.left - edge.right);
  const bottom = height - edge.bottom;
  const ticks = niceTicks(Math.max(least, ...points.map((p) => p.value)));
  const top = ticks.at(-1) ?? 1;
  const y = (value: number) => bottom - (value / top) * (bottom - edge.top);
  const left = (point: Point) => edge.left + x(point, inner);
  const chosen = active === null ? undefined : points[active];

  const follow = (event: PointerEvent<SVGSVGElement>) => {
    const pointer = event.clientX - event.currentTarget.getBoundingClientRect().left;
    let nearest = 0;
    points.forEach((point, i) => {
      if (Math.abs(left(point) - pointer) < Math.abs(left(points[nearest] ?? point) - pointer)) nearest = i;
    });
    setActive(points.length ? nearest : null);
  };
  const step = (event: KeyboardEvent) => {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!move || !points.length) return;
    event.preventDefault();
    setActive((at) => Math.min(points.length - 1, Math.max(0, (at ?? points.length) + move)));
  };

  return (
    <div className="chart" ref={box} style={{ height }}>
      {width > 0 && (
        <svg
          width={width}
          height={height}
          role="img"
          aria-label={label}
          tabIndex={0}
          onPointerMove={follow}
          onPointerDown={follow}
          onPointerLeave={() => setActive(null)}
          onBlur={() => setActive(null)}
          onKeyDown={step}
        >
          {ticks.map((value) => (
            <g key={value}>
              <line className="grid" x1={edge.left} x2={width - edge.right} y1={y(value)} y2={y(value)} />
              <text x={edge.left - 8} y={y(value) + 4} textAnchor="end">
                {plain(value)}
              </text>
            </g>
          ))}
          {marks(inner).map(({ at, offset }) => (
            <text key={at} x={edge.left + offset} y={height - 6} textAnchor="middle">
              {tick(at)}
            </text>
          ))}
          {children({ width: inner, height: bottom, y }, active)}
        </svg>
      )}
      {chosen && (
        <div className="tooltip" style={{ left: Math.min(Math.max(left(chosen), 80), width - 80), top: 0 }}>
          <strong>{chosen.detail}</strong>
          <span>{chosen.title}</span>
        </div>
      )}
    </div>
  );
}

export function LineChart({ from, to, every, ...props }: ChartProps & { from: number; to: number; every: number }) {
  const x = (point: Point, inner: number) => ((point.at - from) / Math.max(1, to - from)) * inner;
  const marks = (inner: number) =>
    roundTimes(from, to, marksThatFit(inner)).map((at) => ({ at, offset: ((at - from) / Math.max(1, to - from)) * inner }));
  const runs: Point[][] = [];
  props.points.forEach((point, i) => {
    const previous = props.points[i - 1];
    if (!previous || point.at - previous.at > 2 * every) runs.push([]);
    runs.at(-1)?.push(point);
  });
  return (
    <Frame {...props} x={x} marks={marks}>
      {({ width, height, y }, active) => {
        const place = (p: Point) => `${edge.left + x(p, width)},${y(p.value)}`;
        const chosen = active === null ? undefined : props.points[active];
        return (
          <>
            {runs.map((run) => {
              const first = run[0];
              const last = run.at(-1);
              if (!first || !last) return null;
              const line = `M${run.map(place).join("L")}`;
              return (
                <g key={first.at}>
                  <path className="area" d={`${line}L${edge.left + x(last, width)},${height}L${edge.left + x(first, width)},${height}Z`} />
                  {run.length === 1 ? (
                    <circle className="dot" cx={edge.left + x(first, width)} cy={y(first.value)} r={4} />
                  ) : (
                    <path className="line" d={line} />
                  )}
                </g>
              );
            })}
            {chosen && (
              <>
                <line className="crosshair" x1={edge.left + x(chosen, width)} x2={edge.left + x(chosen, width)} y1={edge.top} y2={height} />
                <circle className="dot" cx={edge.left + x(chosen, width)} cy={y(chosen.value)} r={5} />
              </>
            )}
          </>
        );
      }}
    </Frame>
  );
}

export function BarChart(props: ChartProps) {
  const order = new Map(props.points.map((point, i) => [point.at, i]));
  const x = (point: Point, inner: number) => (((order.get(point.at) ?? 0) + 0.5) / props.points.length) * inner;
  const marks = (inner: number) => {
    const step = Math.ceil(props.points.length / marksThatFit(inner));
    return props.points.filter((_, i) => i % step === 0).map((point) => ({ at: point.at, offset: x(point, inner) }));
  };
  return (
    <Frame {...props} x={x} marks={marks}>
      {({ width, height, y }, active) => {
        const thick = Math.max(1, Math.min(24, width / props.points.length - 2));
        return props.points.map((point, i) => {
          const tall = height - y(point.value);
          const round = Math.min(4, thick / 2, tall);
          const start = edge.left + x(point, width) - thick / 2;
          return (
            <path
              key={point.at}
              className={active === i ? "bar-mark active" : "bar-mark"}
              d={`M${start},${height}v${round - tall}q0,${-round} ${round},${-round}h${thick - 2 * round}q${round},0 ${round},${round}v${tall - round}Z`}
            />
          );
        });
      }}
    </Frame>
  );
}
