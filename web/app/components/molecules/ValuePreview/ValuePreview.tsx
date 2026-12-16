import React from "react";
import CodePreview from "@/app/components/atoms/CodePreview";
import Tooltip from "@/app/components/atoms/Tooltip";
import { formatCompactJSON, formatJSON } from "@/utils/jsonUtils";
import styles from "./ValuePreview.module.css";

export interface ValuePreviewProps {
  title: string;
  value: unknown;
  icon?: React.ReactNode;
}

// A value as compact JSON clipped to two lines, shown in full on hover
const ValuePreview: React.FC<ValuePreviewProps> = ({ title, value, icon }) => (
  <Tooltip
    trigger={<code className={styles.value}>{formatCompactJSON(value)}</code>}
  >
    <CodePreview title={title} icon={icon} code={formatJSON(value)} />
  </Tooltip>
);

export default ValuePreview;
