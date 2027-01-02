import { Link, useNavigate } from 'react-router-dom';
import { Banner, Button, Cover, EmptyState, Loading } from '../../components/ui';
import RangeChips from '../../components/charts/RangeChips';
import Stat from '../../components/charts/Stat';
import { rangeFrom } from '../../components/charts/weeks';
import { useMyBooksAnalytics } from '../../services/analytics';
import { bookAnalyticsPath } from './paths';

// A writer's own books: readers, new readers, finishes, comments and rooms
// (portal-analytics R4). Counts only; no reader is named anywhere.

const COLUMNS = ['Book', 'Readers', 'New', 'Finished', 'Comments', 'Rooms now'];

const Num = ({ children }) => <span className="font-bold text-ink-title tabular-nums">{children}</span>;

const MyBooksTab = ({ params, update }) => {
  const navigate = useNavigate();
  const weeks = rangeFrom(params);
  const { data, isLoading, error, refetch } = useMyBooksAnalytics(weeks);
  const books = data?.books ?? [];

  // A row opens the book; its link does the same for keyboards (R4.5).
  const open = (bookId) => (e) => {
    if (e.target.closest('a, button')) return;
    navigate(bookAnalyticsPath(bookId, weeks));
  };

  return (
    <>
      <RangeChips weeks={weeks} onChange={(n) => update({ weeks: n === 12 ? null : String(n) })} />

      {isLoading && <Loading />}
      {error && <Banner message={`Couldn't load your books: ${error.message}`} onRetry={refetch} />}
      {data && books.length === 0 && (
        <EmptyState
          title="No books yet"
          body="Upload a book and you'll see who reads it, how far they get, and what rooms make of it."
          action={<Button onClick={() => navigate('/upload')}>Upload book</Button>}
        />
      )}
      {books.length > 0 && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <Stat label="Readers" value={data.totals.readers} sub="Across your books" />
            <Stat label="New readers" value={data.totals.new_readers} sub={`In the last ${weeks} weeks`} />
            <Stat label="Comments" value={data.totals.comments} sub={`In the last ${weeks} weeks`} />
            <Stat label="Rooms reading now" value={data.totals.rooms_now} sub="Rooms whose current book is yours" />
          </div>

          <div className="overflow-x-auto bg-surface-1 rounded-card">
            <table className="min-w-full text-[13px] border-collapse">
              <thead>
                <tr className="hairline-b">
                  {COLUMNS.map((h) => (
                    <th key={h} className="px-4 py-3 text-left whitespace-nowrap text-[11px] font-bold tracking-[1px] uppercase text-ink-meta">{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {books.map((b) => (
                  <tr key={b.book_id} className="hairline-b last:shadow-none align-middle cursor-pointer hover:bg-surface-2" onClick={open(b.book_id)}>
                    <td className="px-4 py-3 min-w-[240px]">
                      <span className="flex items-center gap-3">
                        <Cover src={b.cover_image_url} title={b.title} className="w-9 h-12 rounded-cover-s" />
                        <Link to={bookAnalyticsPath(b.book_id, weeks)} className="text-link font-bold hover:underline break-words">{b.title}</Link>
                      </span>
                    </td>
                    <td className="px-4 py-3"><Num>{b.readers}</Num></td>
                    <td className="px-4 py-3"><Num>{b.new_readers}</Num></td>
                    <td className="px-4 py-3">
                      {/* Hidden under 5 readers, so one reader can't be picked out (R5.5). */}
                      {b.finished == null
                        ? <span className="text-xs text-ink-holder whitespace-nowrap">From 5 readers</span>
                        : <Num>{b.finished}</Num>}
                    </td>
                    <td className="px-4 py-3"><Num>{b.comments}</Num></td>
                    <td className="px-4 py-3"><Num>{b.rooms_now}</Num></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </>
  );
};

export default MyBooksTab;
