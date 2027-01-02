// One book's analytics, keeping the range unless it's the default 12 weeks.
export const bookAnalyticsPath = (bookId, weeks) =>
  `/analytics/books/${encodeURIComponent(bookId)}${weeks === 12 ? '' : `?weeks=${weeks}`}`;
