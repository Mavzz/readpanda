import { useId } from 'react';
import { useSearchParams } from 'react-router-dom';
import { EmptyState, PageHeader } from '../components/ui';
import TabList from '../components/TabList';
import { isAdmin, useMe } from '../services/analytics';
import MyBooksTab from './analytics/MyBooksTab';

// Analytics (portal-analytics): every writer's own books, and for admins
// the platform. The tab and range live in the URL (R7.1).

const TABS = [
  { id: 'books', label: 'My books', subtitle: 'How your books are being read.' },
  { id: 'platform', label: 'Platform', subtitle: 'Signups, readers and discussion across ReadPanda.', adminOnly: true },
];

// Until the Platform tab is built.
const Placeholder = () => <EmptyState title="Coming soon" />;

const PANELS = { books: MyBooksTab, platform: Placeholder };

const AnalyticsPage = () => {
  const [params, setParams] = useSearchParams();
  const { data: me } = useMe();
  const tabs = TABS.filter((t) => !t.adminOnly || isAdmin(me));
  const baseId = useId();
  const idFor = (part) => `${baseId}-${part}`;
  // A writer sent a Platform link lands on their books (R6.1).
  const current = tabs.some((t) => t.id === params.get('tab')) ? params.get('tab') : 'books';
  const tab = tabs.find((t) => t.id === current);
  const Panel = PANELS[current];

  // Switching tab keeps the range; changing the range replaces the entry.
  const update = (changes, { push = false } = {}) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      Object.entries(changes).forEach(([k, v]) => (v == null ? next.delete(k) : next.set(k, v)));
      return next;
    }, { replace: !push });
  };

  return (
    <>
      <PageHeader title="Analytics" subtitle={tab.subtitle} />
      {tabs.length > 1 && (
        <TabList tabs={tabs} current={current} onSelect={(id) => id !== current && update({ tab: id }, { push: true })} idFor={idFor} label="Analytics" />
      )}
      <div role={tabs.length > 1 ? 'tabpanel' : undefined} id={idFor('panel')} aria-labelledby={tabs.length > 1 ? idFor(`tab-${current}`) : undefined} className="flex flex-col gap-6">
        <Panel key={current} params={params} update={update} />
      </div>
    </>
  );
};

export default AnalyticsPage;
