import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { Card } from '../ui';
import { chartTheme } from './chartTheme';

// Counts per week as bars, one or two series. rows come from
// withWeekLabels; series is [{ key, label, color }].
//
// A null value is a week that wasn't tracked (portal-analytics R6.4): it
// draws no bar and says "Not tracked", rather than passing for zero.

const NOT_TRACKED = 'Not tracked';
const shown = (v) => (v == null ? NOT_TRACKED : v);

// A swatch beside the name: identity never rests on colour alone. A single
// series needs none; the title already says what it is.
const Legend = ({ series }) => (
  <ul className="m-0 p-0 list-none flex flex-wrap gap-4" aria-hidden="true">
    {series.map((s) => (
      <li key={s.key} className="inline-flex items-center gap-2 text-xs font-bold text-ink-body">
        <span className="w-2.5 h-2.5 rounded-[3px]" style={{ background: s.color }} />
        {s.label}
      </li>
    ))}
  </ul>
);

// Every series for the hovered week, values first.
const WeekTooltip = ({ active, payload, label, series }) => {
  if (!active || !payload?.length) return null;
  const row = payload[0]?.payload ?? {};
  return (
    <div className="bg-surface-3 rounded-field px-3 py-2.5 flex flex-col gap-1.5 shadow-[0_20px_40px_color-mix(in_srgb,var(--rp-page)_40%,transparent)]">
      <span className="text-[11px] font-bold text-ink-holder">{label}</span>
      {series.map((s) => (
        <span key={s.key} className="inline-flex items-center gap-2 text-xs">
          <span className="w-3 h-0.5 rounded-full" style={{ background: s.color }} />
          <strong className="text-ink-title tabular-nums">{shown(row[s.key])}</strong>
          {series.length > 1 && <span className="text-ink-holder">{s.label}</span>}
        </span>
      ))}
    </div>
  );
};

// With its numbers as a table for screen readers (portal-moderation R9.2,
// portal-analytics R9.3).
const WeeklyChart = ({ title, rows, series, note }) => {
  const theme = chartTheme();
  return (
    <Card className="flex flex-col gap-4">
      <figure className="m-0 flex flex-col gap-4">
        <figcaption className="flex flex-wrap items-baseline justify-between gap-3">
          <span className="text-sm font-extrabold text-ink-title">{title}</span>
          {series.length > 1 && <Legend series={series} />}
        </figcaption>
        <div className="h-60" aria-hidden="true">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={rows} barGap={2} barCategoryGap="20%" margin={{ top: 4, right: 4, bottom: 0, left: -12 }} accessibilityLayer={false}>
              <CartesianGrid vertical={false} stroke={theme.grid} />
              <XAxis dataKey="label" tickLine={false} axisLine={{ stroke: theme.grid }} tick={{ fill: theme.axis, fontSize: 11 }} interval="preserveStartEnd" minTickGap={16} />
              {/* An empty range still shows its axis, every week at zero. */}
              <YAxis allowDecimals={false} domain={[0, (max) => Math.max(max, 4)]} tickLine={false} axisLine={false} tick={{ fill: theme.axis, fontSize: 11 }} />
              <Tooltip cursor={{ fill: theme.cursor }} content={<WeekTooltip series={series} />} />
              {series.map((s) => (
                <Bar key={s.key} dataKey={s.key} name={s.label} fill={s.color} maxBarSize={24} radius={[4, 4, 0, 0]} isAnimationActive={false} />
              ))}
            </BarChart>
          </ResponsiveContainer>
        </div>
        <table className="sr-only">
          <caption>{title}</caption>
          <thead>
            <tr><th scope="col">Week</th>{series.map((s) => <th key={s.key} scope="col">{s.label}</th>)}</tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.week_start}><th scope="row">{r.label}</th>{series.map((s) => <td key={s.key}>{shown(r[s.key])}</td>)}</tr>
            ))}
          </tbody>
        </table>
      </figure>
      {note && <p className="m-0 text-xs text-ink-holder">{note}</p>}
    </Card>
  );
};

export default WeeklyChart;
