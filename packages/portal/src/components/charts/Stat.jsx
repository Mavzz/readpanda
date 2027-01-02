import { Card, Eyebrow } from '../ui';

// A headline number: label, value, and a line of context.
const Stat = ({ label, value, sub }) => (
  <Card className="flex flex-col gap-2">
    <Eyebrow>{label}</Eyebrow>
    <span className="text-[30px] leading-none font-extrabold tracking-[-0.5px] text-ink-title">{value}</span>
    {sub && <span className="text-xs text-ink-holder">{sub}</span>}
  </Card>
);

export default Stat;
