import {useLayoutEffect, useRef} from "react";

// How far the tab labels are shortened, set as data-fit on the tab bar:
// 0 full labels; 1 the service tab shows its icon only; 2 the main tabs take
// their short labels too; 3 the main tabs drop their icons; 4 nothing fits, so
// labels may be cut with an ellipsis.
const lastFit = 4;

// Picks the first fit at which the tab bar does not overflow and the main tabs
// (data-main-tab) come out equally wide. Measuring the real text, not a fixed
// width threshold, keeps it right for every font, language and unread badge.
export function useFittingTabs<T extends HTMLElement>() {
    const bar = useRef<T>(null);
    const fit = () => {
        const node = bar.current;
        // A hidden bar measures zero; the observer runs again once it shows.
        if (!node || node.clientWidth === 0) return;
        for (let level = 0; level <= lastFit; level++) {
            node.dataset.fit = String(level);
            if (level === lastFit) return;
            if (node.scrollWidth > node.clientWidth) continue;
            const widths = [...node.querySelectorAll<HTMLElement>("[data-main-tab]")].map((tab) => tab.getBoundingClientRect().width);
            if (Math.max(...widths) - Math.min(...widths) > 1) continue;
            return;
        }
    };
    // Labels and badges change with renders; the width changes with the column.
    useLayoutEffect(fit);
    useLayoutEffect(() => {
        const node = bar.current;
        if (!node) return;
        const observer = new ResizeObserver(() => fit());
        observer.observe(node);
        return () => observer.disconnect();
    }, []);
    return bar;
}
