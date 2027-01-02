import { useId } from 'react';
import { useSearchParams } from 'react-router-dom';
import { PageHeader } from '../components/ui';
import TabList from '../components/TabList';
import QueueTab from './moderation/QueueTab';
import ReadersTab from './moderation/ReadersTab';
import RoomsTab from './moderation/RoomsTab';
import SuspendedTab from './moderation/SuspendedTab';
import StatsTab from './moderation/StatsTab';

// Moderation, in tabs (portal-moderation R8.1): today's queue first, then
// the overviews. Which tab, and each tab's filters, live in the URL so links
// and the back button work (R6.2).

const TABS = [
  { id: 'queue', label: 'Queue', subtitle: 'What readers reported, newest first. Acting on one closes every open report on the same thing.' },
  { id: 'readers', label: 'Readers', subtitle: 'Reports grouped by the reader they\'re about: their profile, comments and rooms.' },
  { id: 'rooms', label: 'Rooms', subtitle: 'Reports grouped by room.' },
  { id: 'suspended', label: 'Suspended', subtitle: 'Who is suspended now, and who has been before.' },
  { id: 'stats', label: 'Stats', subtitle: 'How much is reported, and how fast it gets dealt with.' },
];

const PANELS = { queue: QueueTab, readers: ReadersTab, rooms: RoomsTab, suspended: SuspendedTab, stats: StatsTab };

const ReportsPage = () => {
  const [params, setParams] = useSearchParams();
  const baseId = useId();
  const idFor = (part) => `${baseId}-${part}`;
  const current = TABS.some((t) => t.id === params.get('tab')) ? params.get('tab') : 'queue';
  const tab = TABS.find((t) => t.id === current);
  const Panel = PANELS[current];

  // A new tab is a new history entry, with that tab's defaults.
  const selectTab = (id) => {
    if (id !== current) setParams({ tab: id });
  };
  // A filter changes the entry in place, unless push is set (a row opening
  // the filtered queue, so back returns to the list). null removes a key.
  const update = (changes, { push = false } = {}) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      next.set('tab', changes.tab ?? current);
      Object.entries(changes).forEach(([k, v]) => (v == null ? next.delete(k) : next.set(k, v)));
      return next;
    }, { replace: !push });
  };

  return (
    <>
      <PageHeader title="Reports" subtitle={tab.subtitle} />
      <TabList tabs={TABS} current={current} onSelect={selectTab} idFor={idFor} label="Moderation" />
      <div role="tabpanel" id={idFor('panel')} aria-labelledby={idFor(`tab-${current}`)} className="flex flex-col gap-6">
        <Panel key={current} params={params} update={update} />
      </div>
    </>
  );
};

export default ReportsPage;
