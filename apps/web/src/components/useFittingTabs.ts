// Shared with the desktop client: keep in step with apps/desktop/frontend/src (same markup and classes).
import {useLayoutEffect, useState, type DependencyList} from "react";

// How far the tab labels are shortened, set as data-fit on the tab bar:
// 0 full labels; 1 the service tab shows its icon only; 2 the main tabs take
// their short labels too; 3 the main tabs drop their icons; 4 nothing fits, so
// labels may be cut with an ellipsis.
const lastFit = 4;

// Picks the first fit at which the tab bar does not overflow and the main tabs
// (data-main-tab) come out equally wide. Measuring the real text, not a fixed
// width threshold, keeps it right for every font, language and unread badge.
function fit(node: HTMLElement) {
    // A hidden bar measures zero; the observer runs again once it shows.
    if (node.clientWidth === 0) return;
    for (let level = 0; level <= lastFit; level++) {
        node.dataset.fit = String(level);
        if (level === lastFit) return;
        if (node.scrollWidth > node.clientWidth) continue;
        const widths = [...node.querySelectorAll<HTMLElement>("[data-main-tab]")].map((tab) => tab.getBoundingClientRect().width);
        if (Math.max(...widths) - Math.min(...widths) > 1) continue;
        return;
    }
}

// useFittingTabs returns a ref callback for the tab bar. Each pass forces
// several layouts, so it runs only when the bar appears or changes size, or
// when something in deps changes: what the tabs show (labels, badge counts).
// It does not run on every render: the channels page re-renders whenever
// someone starts or stops speaking.
export function useFittingTabs<T extends HTMLElement>(deps: DependencyList) {
    const [bar, setBar] = useState<T | null>(null);
    useLayoutEffect(() => {
        if (!bar) return;
        const observer = new ResizeObserver(() => fit(bar));
        observer.observe(bar);
        return () => observer.disconnect();
    }, [bar]);
    useLayoutEffect(() => {
        if (bar) fit(bar);
    }, [bar, ...deps]);
    return setBar;
}
