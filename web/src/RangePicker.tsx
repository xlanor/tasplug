import { type Range, ranges } from "./api";

interface Props<T extends Range> {
  options: readonly T[];
  value: T;
  onChange: (range: T) => void;
}

export function RangePicker<T extends Range>({ options, value, onChange }: Props<T>) {
  return (
    <div className="segments" role="group" aria-label="Time range">
      {options.map((option) => (
        <button type="button" key={option} aria-pressed={option === value} onClick={() => onChange(option)}>
          {ranges[option]}
        </button>
      ))}
    </div>
  );
}
