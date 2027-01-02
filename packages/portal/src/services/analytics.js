import { useQuery } from '@tanstack/react-query';
import { api } from './api';

// Writer and platform analytics (portal-analytics), and who's signed in.

// GET /users/me → { user_id, username, role, … }. The role only picks the
// sidebar and landing page (R3); every admin route still checks it. Not kept
// in localStorage, so a changed role shows on the next load. Sign-out clears
// it with the rest of the query cache.
export const useMe = () =>
  useQuery({
    queryKey: ['me'],
    queryFn: () => api.get('/users/me'),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });

export const isAdmin = (me) => me?.role === 'admin';

export const ANALYTICS_KEY = ['analytics'];

// GET /analytics/me/books?weeks= → { range_start, totals, books } (R4).
export const useMyBooksAnalytics = (weeks) =>
  useQuery({
    queryKey: [...ANALYTICS_KEY, 'me-books', weeks],
    queryFn: () => api.get(`/analytics/me/books?weeks=${weeks}`),
  });
