import { useRef } from 'react';

// A tab list the keyboard can drive (portal-moderation R9.1, portal-analytics
// R9.3): arrows, Home and End move between tabs and open them; only the
// current tab is in the Tab order. tabs is [{ id, label }]; idFor(part)
// gives the page's ids, so the panel can point back at its tab.
const TabList = ({ tabs, current, onSelect, idFor, label }) => {
  const refs = useRef({});
  const onKeyDown = (e) => {
    const i = tabs.findIndex((t) => t.id === current);
    const next = {
      ArrowRight: (i + 1) % tabs.length,
      ArrowLeft: (i - 1 + tabs.length) % tabs.length,
      Home: 0,
      End: tabs.length - 1,
    }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    onSelect(tabs[next].id);
    refs.current[tabs[next].id]?.focus();
  };
  return (
    <div role="tablist" aria-label={label} className="flex gap-1 overflow-x-auto bg-well rounded-full p-1 self-start max-w-full" onKeyDown={onKeyDown}>
      {tabs.map((t) => {
        const selected = t.id === current;
        return (
          <button
            key={t.id}
            ref={(el) => { refs.current[t.id] = el; }}
            type="button"
            role="tab"
            id={idFor(`tab-${t.id}`)}
            aria-selected={selected}
            aria-controls={idFor('panel')}
            tabIndex={selected ? 0 : -1}
            onClick={() => onSelect(t.id)}
            className={`h-9 px-4 shrink-0 rounded-full text-sm ${selected ? 'bg-surface-2 text-ink-title font-extrabold' : 'text-ink-body font-bold hover:bg-surface-1'}`}
          >
            {t.label}
          </button>
        );
      })}
    </div>
  );
};

export default TabList;
