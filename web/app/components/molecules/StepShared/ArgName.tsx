import React from "react";
import type { AttributeSpec } from "@/app/api";
import { useT } from "@/app/i18n";
import { ArgType, getArgIcon } from "@/utils/iconRegistry";
import { getAttributeModifiers, ROLE_ARG_TYPE } from "@/utils/stepUtils";
import ArgModifiers from "./ArgModifiers";
import SchemaInfo from "./SchemaInfo";
import styles from "./StepAttributesSection.module.css";

interface ArgNameProps {
  name: string;
  spec: AttributeSpec;
}

export const ARG_TYPE_TITLE_KEY: Record<ArgType, string> = {
  required: "attribute.roleRequired",
  optional: "attribute.roleOptional",
  const: "attribute.roleConst",
  meta: "attribute.roleMeta",
  feed: "attribute.roleFeed",
  output: "attribute.roleOutput",
  metric: "attribute.roleMetric",
};

const ArgName: React.FC<ArgNameProps> = ({ name, spec }) => {
  const t = useT();
  const argType = ROLE_ARG_TYPE[spec.role];
  const { Icon, className } = getArgIcon(argType);
  return (
    <div className={styles.argName}>
      <span title={t(ARG_TYPE_TITLE_KEY[argType])}>
        <Icon className={className} />
      </span>
      <span className={styles.argNameText} title={name}>
        {name}
      </span>
      <SchemaInfo name={name} />
      <ArgModifiers modifiers={getAttributeModifiers(spec)} t={t} />
    </div>
  );
};

export default ArgName;
