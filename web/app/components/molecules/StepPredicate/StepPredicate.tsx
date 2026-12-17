import React from "react";
import { Step } from "@/app/api";
import CodePreview from "@/app/components/atoms/CodePreview";
import StepSection from "@/app/components/atoms/StepSection";
import Tooltip from "@/app/components/atoms/Tooltip";
import StepInfoDisplay from "@/app/components/molecules/StepShared/StepInfoDisplay";
import { formatScriptPreview } from "@/utils/stepFooterUtils";
import { useT } from "@/app/i18n";
import { IconPredicate } from "@/utils/iconRegistry";

interface StepPredicateProps {
  step: Step;
}

const StepPredicate: React.FC<StepPredicateProps> = ({ step }) => {
  const t = useT();

  if (!step.predicate) {
    return null;
  }

  const inline = formatScriptPreview(
    step.predicate.source,
    step.predicate.language
  );

  return (
    <StepSection className="step-args-section">
      <Tooltip
        trigger={
          <StepInfoDisplay
            displayInfo={{
              icon: IconPredicate,
              text: inline,
              className: "endpoint-script",
            }}
          />
        }
      >
        <CodePreview
          title={t("stepPredicate.title", {
            language: step.predicate.language,
          })}
          icon={<IconPredicate />}
          code={step.predicate.source}
        />
      </Tooltip>
    </StepSection>
  );
};

export default StepPredicate;
