import React from "react";
import { useLocaleMs } from "@/app/hooks/useLocaleMs";
import {
  IconArrayMultiple,
  IconAttributeMatch,
  IconDuration,
  IconMapping,
} from "@/utils/iconRegistry";
import type { AttributeModifier } from "@/utils/stepUtils";
import CodePreview from "@/app/components/atoms/CodePreview";
import CollectIcon from "@/app/components/atoms/CollectIcon";
import Tooltip from "@/app/components/atoms/Tooltip";
import TooltipSection from "@/app/components/atoms/TooltipSection";
import styles from "./StepAttributesSection.module.css";

interface ArgModifiersProps {
  modifiers: AttributeModifier[];
  t: (key: string, vars?: Record<string, string | number>) => string;
}

interface CompactDeadlineProps {
  deadline: number;
}

const CompactDeadline: React.FC<CompactDeadlineProps> = ({ deadline }) => {
  const { ms } = useLocaleMs();
  return ms(deadline, { useAbbreviations: true, includeMs: true });
};

const ArgModifiers: React.FC<ArgModifiersProps> = ({ modifiers, t }) => (
  <>
    {modifiers.map((mod) => {
      let trigger: React.ReactNode;
      let content: React.ReactNode;
      switch (mod.kind) {
        case "collect": {
          const mode = mod.collect && (
            <CollectIcon collect={mod.collect} className={styles.collectIcon} />
          );
          const each = mod.forEach && <IconArrayMultiple />;
          trigger = (
            <>
              {mode}
              {each}
            </>
          );
          content = (
            <>
              {mod.collect && (
                <TooltipSection
                  title={t("stepEditor.collectSelect")}
                  labelIcon={mode}
                >
                  {t(`stepEditor.collect.${mod.collect}`)}
                </TooltipSection>
              )}
              {each && (
                <TooltipSection
                  title={t("attribute.modifierForEach")}
                  labelIcon={each}
                >
                  {t("attribute.modifierForEachHint")}
                </TooltipSection>
              )}
            </>
          );
          break;
        }
        case "match":
          trigger = <IconAttributeMatch />;
          content = (
            <CodePreview
              title={t("attribute.modifierMatchTitle", {
                language: mod.script.language,
              })}
              icon={trigger}
              code={mod.script.source}
            />
          );
          break;
        case "deadline":
          trigger = <IconDuration />;
          content = (
            <TooltipSection
              title={t("attribute.modifierDeadline")}
              labelIcon={trigger}
            >
              <CompactDeadline deadline={mod.deadline} />
            </TooltipSection>
          );
          break;
        case "mapping": {
          const { name, selector } = mod.mapping;
          trigger = <IconMapping />;
          content = (
            <TooltipSection
              title={t("attribute.modifierMapping")}
              labelIcon={trigger}
            >
              {name && (
                <TooltipSection
                  title={t(
                    mod.isOutput ? "attribute.mappedFrom" : "attribute.mappedTo"
                  )}
                >
                  {name}
                </TooltipSection>
              )}
              {selector?.source && (
                <CodePreview
                  title={t("attribute.mappedAs")}
                  code={selector.source}
                />
              )}
            </TooltipSection>
          );
          break;
        }
      }
      return (
        <Tooltip
          key={mod.kind}
          className={styles.modifierTrigger}
          trigger={trigger}
        >
          {content}
        </Tooltip>
      );
    })}
  </>
);

export default ArgModifiers;
