import { useState, type ComponentProps } from "react";

const branches = ["main", "master"];

type Props = Omit<ComponentProps<"input">, "value" | "onChange"> & {
  value: string;
  onChange: (value: string) => void;
};

export function BranchInput({ value, onChange, ...input }: Props) {
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const matches = branches.filter((name) => name.startsWith(value));
  const expanded = open && matches.length > 0;

  function close() {
    setActive(-1);
    setOpen(false);
  }

  function choose(branch: string) {
    onChange(branch);
    close();
  }

  return (
    <div className="branch-input">
      <svg width="18" height="18" viewBox="0 0 18 18" fill="currentColor" aria-hidden="true">
        <path d="M1 0h6v6H5v4h4V8h4V6h-2V0h6v6h-2v4h-4v2H7v6H1v-6h2V6H1z" />
        <path fill="#84efc7" d="M3 2h2v2H3zm10 0h2v2h-2zM3 14h2v2H3z" />
      </svg>
      <input
        {...input}
        className="text-input"
        value={value}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={expanded}
        aria-controls="branch-presets"
        aria-activedescendant={expanded && matches[active] ? "branch-" + matches[active] : undefined}
        onClick={() => setOpen(true)}
        onBlur={close}
        onChange={(event) => {
          onChange(event.target.value);
          setActive(-1);
          setOpen(true);
        }}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Escape" && expanded) {
            event.preventDefault();
            close();
          } else if (event.key === "Enter" && expanded && matches[active]) {
            event.preventDefault();
            choose(matches[active]);
          } else if (matches.length && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
            event.preventDefault();
            setOpen(true);
            if (event.key === "ArrowDown") setActive((active + 1) % matches.length);
            else setActive(active <= 0 ? matches.length - 1 : active - 1);
          }
        }}
      />
      <div id="branch-presets" role="listbox" aria-label="Base branch" className="picker-popup picker-list" hidden={!expanded}>
        {matches.map((name, i) => (
          <div
            key={name}
            role="option"
            id={"branch-" + name}
            className="picker-item mono"
            aria-selected={value === name}
            data-highlighted={active === i || undefined}
            onPointerMove={() => setActive(i)}
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => choose(name)}
          >
            {name}
          </div>
        ))}
      </div>
    </div>
  );
}
