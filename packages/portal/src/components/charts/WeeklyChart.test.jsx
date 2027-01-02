import { beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import WeeklyChart from './WeeklyChart';
import { rangeFrom, withWeekLabels } from './weeks';

// Recharts' ResponsiveContainer measures with ResizeObserver, which jsdom lacks.
beforeAll(() => {
  globalThis.ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} };
});

const weeks = [
  { week_start: '2026-10-26', active: null },
  { week_start: '2026-11-02', active: null },
  { week_start: '2026-11-09', active: 7 },
  { week_start: '2026-11-16', active: 3 },
];

describe('WeeklyChart (portal-analytics R6.4, R9.3)', () => {
  it('reads untracked weeks as "Not tracked", not zero', () => {
    render(<WeeklyChart title="Active readers, per week" rows={withWeekLabels(weeks)} series={[{ key: 'active', label: 'Active readers', color: '#000' }]} />);
    const rows = within(screen.getByRole('table', { name: 'Active readers, per week' })).getAllByRole('row').slice(1);
    expect(rows.map((r) => within(r).getByRole('cell').textContent)).toEqual(['Not tracked', 'Not tracked', '7', '3']);
    expect(within(rows[3]).getByRole('rowheader')).toHaveTextContent('This week');
  });

  it('has no legend for one series, since the title names it', () => {
    render(<WeeklyChart title="Signups, per week" rows={withWeekLabels(weeks)} series={[{ key: 'active', label: 'Signups', color: '#000' }]} />);
    expect(document.querySelector('figcaption ul')).toBeNull();
  });

  it('keeps the legend for two series', () => {
    render(<WeeklyChart title="Two" rows={withWeekLabels(weeks)} series={[{ key: 'a', label: 'One', color: '#000' }, { key: 'b', label: 'Other', color: '#111' }]} />);
    const legend = document.querySelector('figcaption ul');
    // aria-hidden: the hidden table already names the series for screen readers.
    expect([...legend.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['One', 'Other']);
  });
});

describe('rangeFrom', () => {
  it('takes 4, 12 or 52 from the URL, else 12', () => {
    expect(rangeFrom(new URLSearchParams('weeks=52'))).toBe(52);
    expect(rangeFrom(new URLSearchParams('weeks=7'))).toBe(12);
    expect(rangeFrom(new URLSearchParams(''))).toBe(12);
  });
});
