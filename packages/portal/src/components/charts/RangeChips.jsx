import { Chip } from '../ui';
import { RANGES } from './weeks';

// 4 / 12 / 52 weeks. onChange gets the number of weeks.
const RangeChips = ({ weeks, onChange }) => (
  <div className="flex flex-wrap gap-2" role="group" aria-label="Range">
    {RANGES.map((n) => (
      <Chip key={n} selected={weeks === n} onClick={() => onChange(n)}>
        {n} weeks
      </Chip>
    ))}
  </div>
);

export default RangeChips;
