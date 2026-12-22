import React from "react";
import styles from "./TextField.module.css";

export interface TextFieldProps extends React.ComponentProps<"input"> {
  icon?: React.ReactNode;
  isInvalid?: boolean;
  isSegment?: boolean;
}

const TextField: React.FC<TextFieldProps> = ({
  children,
  className,
  icon,
  isInvalid,
  isSegment,
  ...inputProps
}) => (
  <span
    className={[styles.field, isSegment && styles.segment, className]
      .filter(Boolean)
      .join(" ")}
  >
    {icon && <span className={styles.icon}>{icon}</span>}
    <input
      type="text"
      {...inputProps}
      className={[styles.input, isInvalid && styles.invalid]
        .filter(Boolean)
        .join(" ")}
    />
    {children && <span className={styles.trailing}>{children}</span>}
  </span>
);

export default TextField;
