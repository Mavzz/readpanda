// The ranges and week labels the moderation stats and the analytics share
// (portal-moderation R7.1, R7.7; portal-analytics R7). Weeks start on Monday;
// the last one hasn't finished.

export const RANGES = [4, 12, 52];

// The range in the URL, 12 weeks unless it's one of RANGES.
export const rangeFrom = (params) => {
  const n = Number(params.get('weeks'));
  return RANGES.includes(n) ? n : 12;
};

export const weekLabel = (start, isLast) => (isLast
  ? 'This week'
  : new Date(`${start}T00:00:00Z`).toLocaleDateString(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' }));

// An API's weeks with a label each, for WeeklyChart.
export const withWeekLabels = (weeks = []) =>
  weeks.map((w, i, all) => ({ ...w, label: weekLabel(w.week_start, i === all.length - 1) }));
