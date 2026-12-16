import React from "react";
import CodePreview from "@/app/components/atoms/CodePreview";
import Tooltip from "@/app/components/atoms/Tooltip";
import { useT } from "@/app/i18n";
import { useAttributeSchema } from "@/app/store/flowStore";
import { IconSchema } from "@/utils/iconRegistry";
import { formatJSON } from "@/utils/jsonUtils";
import styles from "./StepAttributesSection.module.css";

interface SchemaInfoProps {
  name: string;
  className?: string;
  iconClassName?: string;
}

const SchemaInfo: React.FC<SchemaInfoProps> = ({
  name,
  className,
  iconClassName = styles.argModifierCollect,
}) => {
  const t = useT();
  const schema = useAttributeSchema(name);
  if (schema === undefined) {
    return null;
  }
  return (
    <Tooltip
      trigger={
        <span
          className={className}
          role="img"
          aria-label={t("schemaManager.schemaLabel")}
        >
          <IconSchema className={iconClassName} />
        </span>
      }
    >
      <CodePreview
        title={t("schemaManager.schemaLabel")}
        icon={<IconSchema className={iconClassName} />}
        code={formatJSON(schema)}
      />
    </Tooltip>
  );
};

export default SchemaInfo;
