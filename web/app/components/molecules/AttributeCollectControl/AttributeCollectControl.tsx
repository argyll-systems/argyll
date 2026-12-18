import React from "react";
import { InputCollect } from "@/app/api";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import InlineSelectDropdown from "@/app/components/molecules/InlineSelectDropdown";
import { useT } from "@/app/i18n";
import { IconArrayMultiple, IconArraySingle } from "@/utils/iconRegistry";
import styles from "./AttributeCollectControl.module.css";
import { useAttributeCollectControl } from "./useAttributeCollectControl";

interface AttributeCollectControlProps {
  collect?: InputCollect;
  forEach?: boolean;
  onCollectChange: (collect: string) => void;
  onForEachChange: (forEach: boolean) => void;
}

const AttributeCollectControl: React.FC<AttributeCollectControlProps> = ({
  collect: rawCollect,
  forEach,
  onCollectChange,
  onForEachChange,
}) => {
  const t = useT();
  const { collect, collectOptions, shouldShowForEach } =
    useAttributeCollectControl(rawCollect);

  return (
    <SegmentedGroup className={styles.group}>
      <InlineSelectDropdown
        ariaLabel={t("stepEditor.collectSelect")}
        className={styles.select}
        onChange={onCollectChange}
        options={collectOptions}
        value={collect}
      />
      {shouldShowForEach && (
        <InlineSelectDropdown
          ariaLabel={t("stepEditor.forEachSelect")}
          className={styles.select}
          onChange={(v) => onForEachChange(v === "multi")}
          options={[
            {
              value: "single",
              label: t("stepEditor.arraySingleLabel"),
              icon: <IconArraySingle className={styles.icon} />,
            },
            {
              value: "multi",
              label: t("stepEditor.arrayMultiLabel"),
              icon: <IconArrayMultiple className={styles.icon} />,
            },
          ]}
          value={forEach ? "multi" : "single"}
        />
      )}
    </SegmentedGroup>
  );
};

export default AttributeCollectControl;
