import { Banner, Card, Loading } from '../../components/ui';
import { ACTION_LABELS, REASON_LABELS, useModerationStats } from '../../services/moderation';
import { chartTheme } from '../../components/charts/chartTheme';
import { formatHours } from '../../components/charts/formatHours';
import { rangeFrom, withWeekLabels } from '../../components/charts/weeks';
import RangeChips from '../../components/charts/RangeChips';
import Stat from '../../components/charts/Stat';
import WeeklyChart from '../../components/charts/WeeklyChart';

// How much is reported and how fast it's dealt with (portal-moderation R7).

const ageOf = (iso) => formatHours((Date.now() - new Date(iso).getTime()) / 36e5);

// A short labelled list, each count with a bar in proportion. The numbers
// are printed, so it needs no table.
const BarList = ({ title, labels, counts }) => {
  const rows = Object.entries(labels).map(([key, label]) => ({ key, label, count: counts?.[key] ?? 0 }));
  const max = Math.max(1, ...rows.map((r) => r.count));
  return (
    <Card className="flex flex-col gap-3">
      <span className="text-sm font-extrabold text-ink-title">{title}</span>
      <ul className="m-0 p-0 list-none flex flex-col gap-2.5">
        {rows.map((r) => (
          <li key={r.key} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1">
            <span className="text-[13px] text-ink-body truncate">{r.label}</span>
            <span className="text-[13px] font-bold text-ink-title tabular-nums">{r.count}</span>
            <span className="col-span-2 h-2 rounded-full bg-surface-2 overflow-hidden">
              {r.count > 0 && <span className="block h-full rounded-full bg-series-1" style={{ width: `${(r.count / max) * 100}%` }} />}
            </span>
          </li>
        ))}
      </ul>
    </Card>
  );
};

const StatsTab = ({ params, update }) => {
  const weeks = rangeFrom(params);
  const { data, isLoading, error, refetch } = useModerationStats(weeks);
  const theme = chartTheme();

  const rows = withWeekLabels(data?.weeks);
  const reports = [
    { key: 'received', label: 'Received', color: theme.series1 },
    { key: 'resolved', label: 'Resolved', color: theme.series2 },
  ];
  const suspensions = [
    { key: 'suspended', label: 'Suspended', color: theme.series1 },
    { key: 'reinstated', label: 'Reinstated', color: theme.series2 },
  ];
  const undated = data?.undated_suspensions ?? 0;

  return (
    <>
      <RangeChips weeks={weeks} onChange={(n) => update({ weeks: n === 12 ? null : String(n) })} />

      {isLoading && <Loading />}
      {error && <Banner message={`Couldn't load the stats: ${error.message}`} onRetry={refetch} />}
      {data && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <Stat label="Reports received" value={data.totals.received} sub={`In the last ${weeks} weeks`} />
            <Stat
              label="Open now"
              value={data.open_now}
              sub={data.oldest_open_at ? `Oldest waiting ${ageOf(data.oldest_open_at)}` : 'Nothing waiting'}
            />
            <Stat
              label="Median time to resolve"
              value={formatHours(data.resolve_hours.median)}
              sub={data.resolve_hours.p90 == null ? 'Nothing closed in this range' : `90% within ${formatHours(data.resolve_hours.p90)}`}
            />
            <Stat label="Suspensions" value={data.totals.suspended} sub={`${data.totals.reinstated} reinstated`} />
          </div>

          <WeeklyChart title="Reports received and resolved, per week" rows={rows} series={reports} />
          <WeeklyChart
            title="Suspensions and reinstatements, per week"
            rows={rows}
            series={suspensions}
            note={undated > 0
              ? `${undated} suspension${undated === 1 ? ' is' : 's are'} from before history began, so ${undated === 1 ? 'it isn\'t' : 'they aren\'t'} shown.`
              : null}
          />

          <div className="grid grid-cols-1 lg:grid-cols-[3fr_2fr] gap-4">
            <BarList title="What reports came to" labels={ACTION_LABELS} counts={data.actions} />
            <BarList title="Why readers reported" labels={REASON_LABELS} counts={data.reasons} />
          </div>
        </>
      )}
    </>
  );
};

export default StatsTab;
