import React from "react";
import styles from "./CollectIcon.module.css";

export interface CollectIconProps {
  collect: string;
  className?: string;
}

const CollectIcon: React.FC<CollectIconProps> = ({ collect, className }) => (
  <span
    className={[styles.icon, className].filter(Boolean).join(" ")}
    style={{
      maskImage: `url(/icons/collect-${collect}.svg)`,
      WebkitMaskImage: `url(/icons/collect-${collect}.svg)`,
    }}
  />
);

export default CollectIcon;
