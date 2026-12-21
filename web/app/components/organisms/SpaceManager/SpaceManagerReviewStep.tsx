import React from "react";
import ScriptConfigEditor from "@/app/components/organisms/StepEditor/ScriptConfigEditor";
import { useT } from "@/app/i18n";
import { useSteps } from "@/app/store/flowStore";
import { IconPredicate } from "@/utils/iconRegistry";
import { spaceSelectorCompletions } from "@/utils/scriptCompletions";
import styles from "./SpaceManager.module.css";

interface SpaceManagerReviewStepProps {
  isScriptMode: boolean;
  onEditScript: () => void;
  onScriptChange: (script: string) => void;
  selector?: string;
}

const SpaceManagerReviewStep: React.FC<SpaceManagerReviewStepProps> = ({
  isScriptMode,
  onEditScript,
  onScriptChange,
  selector,
}) => {
  const t = useT();
  const steps = useSteps();
  const completions = React.useMemo(
    () => spaceSelectorCompletions(steps),
    [steps]
  );
  return (
    <div className={styles.detail}>
      <ScriptConfigEditor
        Icon={IconPredicate}
        label={t("spaceManager.selectorLabel")}
        completions={completions}
        value={selector ?? ""}
        onChange={onScriptChange}
        readOnly={!isScriptMode}
      />
      {!isScriptMode && (
        <button
          type="button"
          className={styles.advanced}
          onClick={onEditScript}
        >
          {t("spaceManager.editScript")}
        </button>
      )}
    </div>
  );
};

export default SpaceManagerReviewStep;
