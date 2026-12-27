import { Select } from "@base-ui/react/select";
import "./picker.css";

type ChoiceLabel = { label: string; detail?: string };

function ChoiceText({ label, detail }: ChoiceLabel) {
  return (
    <>
      <span>{label}</span>
      {detail && <span className="picker-detail">{detail}</span>}
    </>
  );
}

export function Picker<T extends string | number>({
  label,
  items,
  value,
  onChange,
  doctor = false,
}: {
  label: string;
  items: readonly (ChoiceLabel & { value: T })[];
  value: T;
  onChange: (value: T) => void;
  doctor?: boolean;
}) {
  const selected = items.find((item) => item.value === value);
  return (
    <Select.Root<T> items={items} value={value} onValueChange={(next) => next !== null && onChange(next)} modal={false}>
      <Select.Label className="picker-label">{label}</Select.Label>
      <Select.Trigger className="picker-trigger" data-doctor={doctor || undefined}>
        <Select.Value className="picker-text">{selected && <ChoiceText {...selected} />}</Select.Value>
        <Select.Icon className="picker-icon">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="m4 6 4 4 4-4" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </Select.Icon>
      </Select.Trigger>
      <Select.Portal>
        <Select.Positioner className="picker-position" sideOffset={6} align="start" alignItemWithTrigger={false}>
          <Select.Popup className="picker-popup" data-doctor={doctor || undefined}>
            <Select.List aria-label={label} className="picker-list">
              {items.map((item) => (
                <Select.Item className="picker-item" key={item.value} value={item.value} label={item.label}>
                  <Select.ItemText className="picker-text"><ChoiceText {...item} /></Select.ItemText>
                  <Select.ItemIndicator className="picker-check">
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                      <path d="m3 8 3.4 3.4L13 4.8" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
                    </svg>
                  </Select.ItemIndicator>
                </Select.Item>
              ))}
            </Select.List>
          </Select.Popup>
        </Select.Positioner>
      </Select.Portal>
    </Select.Root>
  );
}
