import { useCallback } from "react";
import { useReactFlow, getViewportForBounds } from "@xyflow/react";
import { useUI } from "@/app/contexts/UIContext";
import { STEP_LAYOUT } from "@/constants/layout";
import { MIN_DIAGRAM_ZOOM } from "@/utils/diagramDetail";

const MAX_ZOOM = 2;
const MAX_FOCUS_ZOOM = 1;

export const useFitView = () => {
  const { diagramContainerRef, panelRef, chatRef } = useUI();
  const { getNodes, getNodesBounds, getZoom, setViewport } = useReactFlow();

  return useCallback(
    (stepIds?: string[]) => {
      const nodes = getNodes().filter(
        ({ id }) => stepIds?.includes(id) ?? true
      );
      if (nodes.length === 0) return;

      const container = diagramContainerRef.current;
      if (!container) return;

      const formWidth = panelRef.current?.offsetWidth ?? 0;
      const isStacked = formWidth >= container.clientWidth;
      const panelWidth = isStacked ? 0 : formWidth;
      const rightEdge = chatRef.current?.offsetLeft ?? container.clientWidth;

      const visibleWidth = rightEdge - panelWidth;

      if (visibleWidth <= 0 || container.clientHeight <= 0) return;

      const bounds = getNodesBounds(nodes);
      const zoom = getZoom();
      const canKeepZoom =
        bounds.width * zoom <= visibleWidth &&
        bounds.height * zoom <= container.clientHeight;

      const viewport = getViewportForBounds(
        bounds,
        visibleWidth,
        container.clientHeight,
        stepIds && canKeepZoom ? zoom : MIN_DIAGRAM_ZOOM,
        stepIds ? Math.max(zoom, MAX_FOCUS_ZOOM) : MAX_ZOOM,
        STEP_LAYOUT.FIT_VIEW_PADDING
      );

      void setViewport({
        x: viewport.x + panelWidth,
        y: viewport.y,
        zoom: viewport.zoom,
      });
    },
    [
      getNodes,
      getNodesBounds,
      getZoom,
      setViewport,
      diagramContainerRef,
      panelRef,
      chatRef,
    ]
  );
};
