import { keepSame } from "./poll-state.mjs";
import { useLayoutEffect, useState } from "react";

// Both desktop and mobile mount the list outside scroll/overflow containers.
export function useSelectPopup(visible, control, list, count) {
  const [position, setPosition] = useState(null);
  useLayoutEffect(() => {
    if (!visible) return;
    const viewport = window.visualViewport;
    const place = () => {
      const rect = control.current.getBoundingClientRect();
      const style = getComputedStyle(control.current);
      const gap = 4, margin = 8;
      const left = viewport?.offsetLeft || 0, top = viewport?.offsetTop || 0;
      const available = viewport?.width || window.innerWidth;
      const below = top + (viewport?.height || window.innerHeight) - rect.bottom - gap - margin;
      const above = rect.top - top - gap - margin;
      const upward = below < Math.min(list.current.scrollHeight + 8, 224) && above > below;
      const maxHeight = Math.max(40, Math.min(280, upward ? above : below));
      const width = Math.min(rect.width, available - margin * 2);
      const height = Math.min(list.current.scrollHeight + 8, maxHeight);
      const next = { position: "fixed", zIndex: 10000, boxSizing: "border-box", margin: 0, left: Math.max(left + margin, Math.min(rect.left, left + available - width - margin)), top: upward ? Math.max(top + margin, rect.top - gap - height) : rect.bottom + gap, width, maxHeight, fontFamily: style.fontFamily, fontSize: style.fontSize, lineHeight: style.lineHeight };
      for (const key of ["--ink", "--paper", "--line", "--selected", "--focus", "--muted", "--control-cursor"]) next[key] = style.getPropertyValue(key);
      setPosition(previous => keepSame(previous, next));
    };
    const scroll = event => { if (!list.current?.contains(event.target)) place(); };
    place();
    const observer = new ResizeObserver(place);
    observer.observe(control.current);
    observer.observe(list.current);
    viewport?.addEventListener("resize", place);
    viewport?.addEventListener("scroll", place);
    window.addEventListener("resize", place);
    document.addEventListener("scroll", scroll, true);
    return () => {
      observer.disconnect();
      viewport?.removeEventListener("resize", place);
      viewport?.removeEventListener("scroll", place);
      window.removeEventListener("resize", place);
      document.removeEventListener("scroll", scroll, true);
    };
  }, [visible, control, list, count]);
  return position || { visibility: "hidden" };
}
