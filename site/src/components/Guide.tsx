import { createContext, useContext, useRef, useEffect, useLayoutEffect } from "react";
import "./guide.css";

type Mood = "guide" | "alert" | "happy" | "curious" | "working";

export function Kit({ mood }: { mood: Mood }) {
  const sprite = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const element = sprite.current!;
    const observer = new IntersectionObserver(([entry]) => {
      element.classList.toggle("in-view", entry.isIntersecting);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  // Replay the new expression without discarding the painted sprite.
  useLayoutEffect(() => {
    for (const animation of sprite.current!.getAnimations()) animation.currentTime = 0;
  }, [mood]);
  return <span ref={sprite} className="kit" data-mood={mood} aria-hidden="true" />;
}

export const AskKit = createContext<((topic?: string) => void) | null>(null);

export function Guide({ message, mood = "guide", topic }: { message: string; mood?: Mood; topic?: string }) {
  const ask = useContext(AskKit);
  return (
    <div className="kit-guide">
      {ask ? (
        <button className="kit-avatar" aria-label="Ask Kit" title="Ask Kit" onClick={() => ask(topic)}>
          <Kit mood={mood} />
        </button>
      ) : (
        <Kit mood={mood} />
      )}
      <p key={message} className="kit-bubble">
        <strong>Kit</strong> {message}
      </p>
    </div>
  );
}
