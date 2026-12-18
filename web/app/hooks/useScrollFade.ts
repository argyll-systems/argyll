import { useRef, useState, useEffect } from "react";

const EDGE_TOLERANCE_PX = 1;

function useEdgeFades(active: boolean, axis: "horizontal" | "vertical") {
  const scrollRef = useRef<HTMLDivElement>(null);
  const [showStart, setShowStart] = useState(false);
  const [showEnd, setShowEnd] = useState(false);

  useEffect(() => {
    const el = scrollRef.current;
    if (!active || !el) {
      setShowStart(false);
      setShowEnd(false);
      return;
    }
    const isHorizontal = axis === "horizontal";
    const update = () => {
      const offset = isHorizontal ? el.scrollLeft : el.scrollTop;
      const overflow = isHorizontal
        ? el.scrollWidth - el.clientWidth
        : el.scrollHeight - el.clientHeight;
      setShowStart(overflow > 0 && offset > EDGE_TOLERANCE_PX);
      setShowEnd(overflow > 0 && overflow - offset > EDGE_TOLERANCE_PX);
    };

    // An accordion or chip can resize inside a fixed-size scroll container.
    const observer = new ResizeObserver(update);
    const observeContent = () => {
      observer.disconnect();
      observer.observe(el);
      for (const child of el.children) observer.observe(child);
      update();
    };
    const children = new MutationObserver(observeContent);
    children.observe(el, { childList: true });
    observeContent();
    el.addEventListener("scroll", update, { passive: true });

    return () => {
      children.disconnect();
      observer.disconnect();
      el.removeEventListener("scroll", update);
    };
  }, [active, axis]);

  return { scrollRef, showStart, showEnd };
}

export function useScrollFade(active = true) {
  const { scrollRef, showStart, showEnd } = useEdgeFades(active, "vertical");
  return { scrollRef, showTopFade: showStart, showBottomFade: showEnd };
}

export function useHorizontalScrollFade() {
  const { scrollRef, showStart, showEnd } = useEdgeFades(true, "horizontal");
  return { scrollRef, showLeftFade: showStart, showRightFade: showEnd };
}
