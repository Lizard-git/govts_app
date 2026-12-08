import { useEffect, useState, type CSSProperties, type ReactNode, type RefObject } from "react";
import { Icon, type IconName } from "./Icon";

// Phone layout of the workspace: the four panes (channels, voice stage, chat,
// settings) sit side by side in one track that slides by a page; the bottom
// dock carries the voice controls and the section tabs. Wider windows keep the
// desktop three-pane layout.

export const mobileQuery = "(max-width: 760px)";
export const mobilePages = ["channels", "stage", "chat", "settings"] as const;
export type MobilePage = typeof mobilePages[number];

export function useNarrow() {
  const [narrow, setNarrow] = useState(() => window.matchMedia(mobileQuery).matches);
  useEffect(() => {
    const list = window.matchMedia(mobileQuery);
    const changed = () => setNarrow(list.matches);
    changed();
    list.addEventListener("change", changed);
    return () => list.removeEventListener("change", changed);
  }, []);
  return narrow;
}

// Places that keep a horizontal drag for themselves: fields, sliders, menus,
// the screen viewer and anything that scrolls sideways.
const ownDrag = "input, textarea, select, [contenteditable=''], [contenteditable='true'], [data-no-swipe], .web-screen-viewer, .participant-menu, .chat-context-menu, .emoji-popover";

function keepsDrag(target: EventTarget | null, root: HTMLElement) {
  for (let node = target instanceof Element ? target : null; node && node !== root; node = node.parentElement) {
    if (node.matches(ownDrag)) return true;
    if (node.scrollWidth > node.clientWidth + 1) {
      const overflow = getComputedStyle(node).overflowX;
      if (overflow === "auto" || overflow === "scroll") return true;
    }
  }
  return false;
}

// Follows a horizontal finger drag on the track and turns it into a page
// change: a quarter of the width or a quick flick moves one page.
export function usePageSwipe(track: RefObject<HTMLElement>, enabled: boolean, index: number, go: (index: number) => void) {
  useEffect(() => {
    const element = track.current;
    if (!enabled || !element) return;
    let drag: { x: number; y: number; time: number; dx: number; horizontal: boolean | null } | null = null;
    const reset = () => {
      element.classList.remove("is-swiping");
      element.style.removeProperty("--web-swipe");
    };
    const start = (event: TouchEvent) => {
      if (event.touches.length !== 1 || keepsDrag(event.target, element)) { drag = null; return; }
      const touch = event.touches[0];
      drag = { x: touch.clientX, y: touch.clientY, time: performance.now(), dx: 0, horizontal: null };
    };
    const move = (event: TouchEvent) => {
      if (!drag || event.touches.length !== 1) return;
      const touch = event.touches[0];
      const dx = touch.clientX - drag.x;
      const dy = touch.clientY - drag.y;
      if (drag.horizontal === null) {
        if (Math.abs(dx) < 10 && Math.abs(dy) < 10) return;
        drag.horizontal = Math.abs(dx) > Math.abs(dy) * 1.2;
        if (!drag.horizontal) { drag = null; return; }
        element.classList.add("is-swiping");
      }
      event.preventDefault();
      // The first and last pages resist being pulled past the edge.
      const edge = (index === 0 && dx > 0) || (index === mobilePages.length - 1 && dx < 0);
      drag.dx = edge ? dx / 3 : dx;
      element.style.setProperty("--web-swipe", `${drag.dx}px`);
    };
    const end = () => {
      const finished = drag;
      drag = null;
      if (!finished?.horizontal) return;
      reset();
      const width = element.parentElement?.clientWidth || element.clientWidth;
      const speed = Math.abs(finished.dx) / Math.max(1, performance.now() - finished.time);
      if (Math.abs(finished.dx) < width * .25 && !(speed > .45 && Math.abs(finished.dx) > 30)) return;
      const next = index + (finished.dx < 0 ? 1 : -1);
      if (next >= 0 && next < mobilePages.length) go(next);
    };
    element.addEventListener("touchstart", start, { passive: true });
    element.addEventListener("touchmove", move, { passive: false });
    element.addEventListener("touchend", end);
    element.addEventListener("touchcancel", end);
    return () => {
      element.removeEventListener("touchstart", start);
      element.removeEventListener("touchmove", move);
      element.removeEventListener("touchend", end);
      element.removeEventListener("touchcancel", end);
      reset();
    };
  }, [track, enabled, index, go]);
}

// Non-current pages stay out of the tab order and away from screen readers.
export function useInactivePages(track: RefObject<HTMLElement>, enabled: boolean, page: MobilePage) {
  useEffect(() => {
    const element = track.current;
    if (!element) return;
    const panes = Array.from(element.querySelectorAll<HTMLElement>(":scope > [data-mobile-page]"));
    for (const pane of panes) pane.inert = enabled && pane.dataset.mobilePage !== page;
    return () => { for (const pane of panes) pane.inert = false; };
  });
}

export type DockTab = { page: MobilePage; icon: IconName; label: string; badge?: number };

export function MobileDock({ page, tabs, label, controls, onPage }: {
  page: MobilePage; tabs: DockTab[]; label: string; controls?: ReactNode; onPage: (page: MobilePage) => void;
}) {
  return <nav className="web-mobile-dock" aria-label={label} style={{ "--web-page": mobilePages.indexOf(page) } as CSSProperties}>
    {controls}
    <div className="web-mobile-tabs" role="tablist">
      <span className="web-mobile-tab-indicator" aria-hidden="true" />
      {tabs.map((tab) => <button key={tab.page} type="button" role="tab" className="web-mobile-tab" aria-selected={tab.page === page}
        aria-label={tab.badge ? `${tab.label} (${tab.badge})` : tab.label} onClick={() => onPage(tab.page)}>
        <span className="web-mobile-tab-icon"><Icon name={tab.icon} />
          {!!tab.badge && <span className="count-badge">{tab.badge > 99 ? "99+" : tab.badge}</span>}</span>
        <span className="web-mobile-tab-label">{tab.label}</span>
      </button>)}
    </div>
  </nav>;
}
