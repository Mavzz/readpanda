import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

vi.mock('./services/api', async (importOriginal) => {
  const real = await importOriginal();
  return { ...real, api: { ...real.api, get: vi.fn() } };
});

import { api } from './services/api';
import App from './App';

const Where = () => <output data-testid="where">{useLocation().pathname}</output>;

// Answers each GET by path; /users/me with the given role, or a failure.
const serve = (me) => {
  api.get.mockImplementation(async (path) => {
    if (path === '/users/me') {
      if (me instanceof Error) throw me;
      return me;
    }
    if (path.startsWith('/admin/reports')) return { reports: [], open_count: 3 };
    if (path === '/books/all') return { books: [] };
    if (path === '/home/our-picks') return { buckets: [] };
    if (path === '/users') return [];
    return {};
  });
};

const renderApp = () => {
  localStorage.setItem('token', 't');
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/']}><App /><Where /></MemoryRouter>
    </QueryClientProvider>,
  );
};

const navLabels = () => within(screen.getAllByRole('navigation')[0]).getAllByRole('link').map((a) => a.textContent.trim());
const ADMIN_ONLY = ['Our picks', 'Reports', 'Users', 'Database'];

beforeEach(() => vi.clearAllMocks());

describe('App by role (portal-analytics R3)', () => {
  it('gives a writer Analytics, hides admin pages, and lands there (R3.2, R3.3)', async () => {
    serve({ username: 'writer', role: 'user' });
    renderApp();
    expect(await screen.findByRole('heading', { name: 'Analytics' })).toBeInTheDocument();
    expect(screen.getByTestId('where')).toHaveTextContent('/analytics');
    const labels = navLabels();
    expect(labels).toEqual(expect.arrayContaining(['Dashboard', 'All books', 'Analytics', 'Buckets', 'Upload book', 'Bulk upload']));
    ADMIN_ONLY.forEach((l) => expect(labels).not.toContain(l));
    // No report count is asked for a writer.
    expect(api.get.mock.calls.some(([p]) => p.startsWith('/admin/reports'))).toBe(false);
  });

  it('gives an admin everything, with the reports badge, and lands on the Dashboard', async () => {
    serve({ username: 'mod', role: 'admin' });
    renderApp();
    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument();
    expect(screen.getByTestId('where')).toHaveTextContent('/dashboard');
    const labels = navLabels();
    ADMIN_ONLY.forEach((l) => expect(labels.some((x) => x.startsWith(l))).toBe(true));
    expect(labels).toContain('Analytics');
    expect(await screen.findByLabelText('3 open')).toBeInTheDocument();
  });

  it('treats an account whose role can\'t be loaded as a writer (R3.4)', async () => {
    serve(new Error('Something went wrong'));
    renderApp();
    expect(await screen.findByRole('heading', { name: 'Analytics' })).toBeInTheDocument();
    ADMIN_ONLY.forEach((l) => expect(navLabels()).not.toContain(l));
  });
});
