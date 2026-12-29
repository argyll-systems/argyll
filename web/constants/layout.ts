export const STEP_LAYOUT = {
  WIDGET_BASE_HEIGHT: 120,
  SECTION_HEIGHT: 25,
  ARG_LINE_HEIGHT: 20,
  VERTICAL_SPACING: 50,
  HORIZONTAL_SPACING: 400,
  VERTICAL_OFFSET: 400,

  EDGE_WIDTH: 2,
  EDGE_MARKER_WIDTH: 1.5,
  REQUIRED_EDGE_Z_OFFSET: 1,
  EDGE_Z_INDEX: -4,
  EDGE_FOCUSED_Z_INDEX: -2,

  FIT_VIEW_PADDING: 0.1,
} as const;

export const ANIMATED_EDGE_CLASS = "edge-animated";

export const EDGE_COLORS = {
  REQUIRED: "var(--color-edge-required)" as const,
  OPTIONAL: "var(--color-edge-optional)" as const,
  GRAYED: "var(--color-edge-grayed)" as const,
};
