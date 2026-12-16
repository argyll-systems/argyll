import React from "react";
import { useT } from "@/app/i18n";
import { ArgType, getArgIcon } from "@/utils/iconRegistry";
import { AttributeModifier } from "@/utils/stepUtils";
import ArgModifiers, { ARG_TYPE_TITLE_KEY } from "./ArgModifiers";
import SchemaInfo from "./SchemaInfo";
import styles from "./StepAttributesSection.module.css";

interface ArgNameProps {
  name: string;
  argType: ArgType;
  modifiers: AttributeModifier[];
}

const ArgName: React.FC<ArgNameProps> = ({ name, argType, modifiers }) => {
  const t = useT();
  const { Icon, className } = getArgIcon(argType);
  return (
    <span className={styles.argName}>
      <span title={t(ARG_TYPE_TITLE_KEY[argType])}>
        <Icon className={className} />
      </span>
      <span className={styles.argNameText} title={name}>
        {name}
      </span>
      <ArgModifiers modifiers={modifiers} t={t} />
      <SchemaInfo name={name} />
    </span>
  );
};

export default ArgName;
