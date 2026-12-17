import React from "react";
import styles from "./StepSection.module.css";

type StepSectionProps = React.HTMLAttributes<HTMLDivElement>;

const StepSection: React.FC<StepSectionProps> = ({ className, ...props }) => (
  <div
    className={[styles.section, className].filter(Boolean).join(" ")}
    {...props}
  />
);

export default StepSection;
