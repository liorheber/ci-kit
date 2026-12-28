import { Analytics, type BeforeSendEvent } from "@vercel/analytics/react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ToolIcon } from "./Icons";

const key = "ci-kit.analytics.v1";
const lifetime = 180 * 24 * 60 * 60 * 1000;
type Choice = "allow" | "decline";

function readChoice(): Choice | null {
  try {
    const stored = localStorage.getItem(key);
    if (!stored) return null;
    const { choice, time } = JSON.parse(stored);
    const age = Date.now() - time;
    if ((choice === "allow" || choice === "decline") && Number.isSafeInteger(time) && age >= 0 && age < lifetime)
      return choice;
    localStorage.removeItem(key);
  } catch {
    // Missing, malformed or inaccessible storage never grants consent.
  }
  return null;
}

export function CookieSettings() {
  const [choice, setChoice] = useState<Choice | null>(null);
  const [open, setOpen] = useState(false);
  const [failed, setFailed] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLElement>(null);
  const enabled = useRef(false);
  const fromFooter = useRef(false);

  useEffect(() => {
    function sync() {
      const saved = readChoice();
      enabled.current = saved === "allow";
      setChoice(saved);
      setOpen(!saved);
      setFailed(false);
    }
    function storage(event: StorageEvent) {
      if (event.key === key || event.key === null) sync();
    }
    function restore(event: PageTransitionEvent) {
      if (event.persisted) sync();
    }
    sync();
    window.addEventListener("storage", storage);
    window.addEventListener("pageshow", restore);
    return () => {
      window.removeEventListener("storage", storage);
      window.removeEventListener("pageshow", restore);
    };
  }, []);

  // Vercel's script outlives the React component. Recheck on every event,
  // including events in other tabs and events queued before withdrawal.
  function beforeSend(event: BeforeSendEvent) {
    if (!enabled.current || readChoice() !== "allow") return null;
    return { ...event, url: event.url.split(/[?#]/, 1)[0] };
  }

  function close() {
    setOpen(false);
    if (fromFooter.current) trigger.current?.focus({ preventScroll: true });
    fromFooter.current = false;
  }

  function save(next: Choice) {
    enabled.current = false;
    try {
      localStorage.setItem(key, JSON.stringify({ choice: next, time: Date.now() }));
    } catch {
      // A full store may still let us remove a previous opt-in.
      try { localStorage.removeItem(key); } catch { /* Storage is blocked. */ }
      setFailed(true);
      setChoice(null);
      return;
    }
    enabled.current = next === "allow";
    setChoice(next);
    setFailed(false);
    close();
  }

  return (
    <>
      <button
        ref={trigger}
        type="button"
        className="cookie-settings"
        aria-expanded={open}
        aria-controls={open ? "cookie-banner" : undefined}
        onClick={() => {
          fromFooter.current = true;
          setOpen(true);
          requestAnimationFrame(() => panel.current?.focus({ preventScroll: true }));
        }}>
        Cookie settings
      </button>
      {open && createPortal(
        <section
          id="cookie-banner"
          className="cookie-banner"
          ref={panel}
          tabIndex={-1}
          aria-labelledby="cookie-title"
          onKeyDown={event => { if (event.key === "Escape") close(); }}>
          <div>
            <h2 id="cookie-title">
              <ToolIcon name="configuration" />
              {choice ? `Analytics is ${choice === "allow" ? "on" : "off"}` : "Allow analytics?"}
            </h2>
            <p>
              With your consent, Lior Heber uses Vercel Web Analytics to count page views without cookies.
              Your choice lasts 180 days. Change it anytime in Cookie settings.{" "}
              <a href="/privacy#optional-analytics">Privacy details</a>
            </p>
            {failed && <p role="alert">Your browser couldn’t save this choice. Analytics is off on this page.</p>}
          </div>
          <div className="cookie-actions">
            <button type="button" className="button compact" onClick={() => save("decline")}>Decline</button>
            <button type="button" className="button compact" onClick={() => save("allow")}>Allow</button>
          </div>
          <button type="button" className="cookie-close" aria-label="Close cookie settings" onClick={close}>×</button>
        </section>, document.body
      )}
      {choice === "allow" && import.meta.env.PROD && <Analytics beforeSend={beforeSend} />}
    </>
  );
}
