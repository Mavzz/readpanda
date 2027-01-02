import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

vi.mock('../../services/analytics', async (importOriginal) => ({
  ...(await importOriginal()),
  useMe: vi.fn(),
  useMyBooksAnalytics: vi.fn(),
}));

import { useMe, useMyBooksAnalytics } from '../../services/analytics';
import AnalyticsPage from '../analyticsPage';

const Where = () => {
  const loc = useLocation();
  return <output data-testid="where">{loc.pathname + loc.search}</output>;
};
const where = () => screen.getByTestId('where').textContent;

const data = {
  range_start: '2026-08-31',
  totals: { readers: 8, new_readers: 7, comments: 2, rooms_now: 1 },
  books: [
    { book_id: 'bk_busy', title: 'Busy', cover_image_url: null, readers: 6, new_readers: 5, finished: 2, comments: 2, rooms_now: 1 },
    { book_id: 'bk_quiet', title: 'Quiet', cover_image_url: null, readers: 2, new_readers: 2, finished: null, comments: 0, rooms_now: 0 },
  ],
};

const renderPage = ({ role = 'user', result = { data, isLoading: false, error: null, refetch: vi.fn() }, entry = '/analytics' } = {}) => {
  useMe.mockReturnValue({ data: { role } });
  useMyBooksAnalytics.mockReturnValue(result);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[entry]}>
        <Routes>
          <Route path="/analytics" element={<AnalyticsPage />} />
          <Route path="/analytics/books/:bookId" element={<p>Book page</p>} />
          <Route path="/upload" element={<p>Upload page</p>} />
        </Routes>
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return userEvent.setup();
};

// A tile's label (not the column header of the same name).
const tile = (label) => within(screen.getAllByText(label).find((el) => el.tagName === 'SPAN').parentElement);
const rowOf = (title) => within(screen.getByRole('link', { name: title }).closest('tr'));

beforeEach(() => vi.clearAllMocks());

describe('Analytics → My books (portal-analytics R4)', () => {
  it('shows totals and one row per book, with finishes hidden under 5 readers (R4.1, R4.2)', () => {
    renderPage();
    expect(useMyBooksAnalytics).toHaveBeenLastCalledWith(12);
    expect(tile('Readers').getByText('8')).toBeInTheDocument();
    expect(tile('New readers').getByText('7')).toBeInTheDocument();
    expect(tile('New readers').getByText('In the last 12 weeks')).toBeInTheDocument();
    expect(tile('Rooms reading now').getByText('1')).toBeInTheDocument();

    const titles = screen.getAllByRole('link').map((a) => a.textContent);
    expect(titles).toEqual(['Busy', 'Quiet']);
    expect(rowOf('Busy').getAllByRole('cell').slice(1).map((c) => c.textContent)).toEqual(['6', '5', '2', '2', '1']);
    expect(rowOf('Quiet').getByText('From 5 readers')).toBeInTheDocument();
  });

  it('changes the range in the URL (R7.1)', async () => {
    const user = renderPage();
    await user.click(screen.getByRole('button', { name: '4 weeks' }));
    expect(useMyBooksAnalytics).toHaveBeenLastCalledWith(4);
    expect(where()).toBe('/analytics?weeks=4');
  });

  it('opens a book from its row, keeping the range (R4.5)', async () => {
    const user = renderPage({ entry: '/analytics?weeks=52' });
    expect(screen.getByRole('link', { name: 'Busy' })).toHaveAttribute('href', '/analytics/books/bk_busy?weeks=52');
    await user.click(rowOf('Busy').getByText('6'));
    expect(where()).toBe('/analytics/books/bk_busy?weeks=52');
  });

  it('offers Upload when there are no books (R4.3)', async () => {
    const user = renderPage({ result: { data: { ...data, books: [] }, isLoading: false, error: null } });
    expect(screen.getByText('No books yet')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Upload book' }));
    expect(where()).toBe('/upload');
  });

  it('says what went wrong, with Try again (R9.2)', async () => {
    const refetch = vi.fn();
    const user = renderPage({ result: { data: undefined, isLoading: false, error: new Error('Something went wrong'), refetch } });
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't load your books: Something went wrong");
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refetch).toHaveBeenCalled();
  });
});

describe('Analytics tabs (portal-analytics R6.1)', () => {
  it('has no tabs for a writer, even sent a Platform link', () => {
    renderPage({ entry: '/analytics?tab=platform' });
    expect(screen.queryByRole('tablist')).toBeNull();
    expect(screen.getByText('How your books are being read.')).toBeInTheDocument();
  });

  it('gives an admin My books and Platform, keeping the range across them', async () => {
    const user = renderPage({ role: 'admin', entry: '/analytics?weeks=4' });
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['My books', 'Platform']);
    await user.click(screen.getByRole('tab', { name: 'Platform' }));
    expect(where()).toBe('/analytics?weeks=4&tab=platform');
    expect(screen.getByRole('tab', { name: 'Platform' })).toHaveAttribute('aria-selected', 'true');
  });
});
