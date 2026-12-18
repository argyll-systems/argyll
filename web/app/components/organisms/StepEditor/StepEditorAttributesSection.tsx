import React from "react";
import { Handling, StepType } from "@/app/api";
import { useT } from "@/app/i18n";
import { IconAdd, IconAttributes } from "@/utils/iconRegistry";
import type { FlowPlanAttributeOptions } from "@/utils/flowPlanAttributeOptions";
import styles from "./StepEditor.module.css";
import formStyles from "./StepEditorForm.module.css";
import type { Attribute, UpdateAttribute } from "./stepEditorTypes";
import AttributeRow from "./AttributeRow";
import { getInnerName, getMappingDirection } from "./stepEditorConstants";

interface StepEditorAttributesSectionProps extends FlowPlanAttributeOptions {
  onAddAttribute: () => void;
  attributes: Attribute[];
  nameSuggestions?: readonly string[];
  onRemoveAttribute: (id: string) => void;
  stepType: StepType;
  handling: Handling;
  onUpdateAttribute: UpdateAttribute;
}

const StepEditorAttributesSection: React.FC<
  StepEditorAttributesSectionProps
> = ({
  onAddAttribute,
  attributes,
  flowInputOptions,
  flowOutputOptions,
  nameSuggestions = [],
  onRemoveAttribute,
  stepType,
  handling,
  onUpdateAttribute,
}) => {
  const t = useT();
  const [expandedId, setExpandedId] = React.useState<string | null>(null);

  const flowMappings =
    stepType === "flow"
      ? {
          input: { options: flowInputOptions, used: new Map<string, string>() },
          output: {
            options: flowOutputOptions,
            used: new Map<string, string>(),
          },
        }
      : undefined;
  const mappingFor = (attr: Attribute) => {
    const direction = getMappingDirection(attr.role);
    return direction && flowMappings?.[direction];
  };
  const compensatedInnerNames = new Set<string>();
  for (const attr of attributes) {
    const name = getInnerName(attr);
    if (attr.compensated) compensatedInnerNames.add(name);
    if (name) mappingFor(attr)?.used.set(name, attr.id);
  }

  return (
    <div className={formStyles.section}>
      <div className={formStyles.sectionHeader}>
        <label className={formStyles.labelWithIcon}>
          <span className={formStyles.labelIcon}>
            <IconAttributes aria-hidden="true" />
          </span>
          {t("stepEditor.attributesLabel")}
        </label>
        <button
          onClick={onAddAttribute}
          className={`${formStyles.iconButton} ${formStyles.addButtonStyle}`}
          title={t("stepEditor.addAttribute")}
        >
          <IconAdd className={styles.iconMd} />
        </button>
      </div>
      <div className={formStyles.argList}>
        {attributes.length === 0 && (
          <div
            className={`${formStyles.attrRow} ${formStyles.attrPlaceholder}`}
            aria-hidden
          >
            <div className={formStyles.attrRowInputs}>
              <div
                className={`${formStyles.placeholderControl} ${formStyles.placeholderIcon}`}
              />
              <div
                className={`${formStyles.placeholderControl} ${formStyles.placeholderSelect}`}
              />
              <div
                className={`${formStyles.placeholderControl} ${formStyles.placeholderInput}`}
              />
              <div
                className={`${formStyles.placeholderControl} ${formStyles.placeholderSmall}`}
              />
              <div
                className={`${formStyles.placeholderControl} ${formStyles.placeholderButton}`}
              />
            </div>
            <div className={formStyles.placeholderHint}>
              {t("stepEditor.attributesHint")}
            </div>
          </div>
        )}
        {attributes.map((attr) => (
          <AttributeRow
            key={attr.id}
            attr={attr}
            flowMapping={mappingFor(attr)}
            handling={handling}
            compensatedInnerNames={compensatedInnerNames}
            nameSuggestions={nameSuggestions}
            onUpdateAttribute={onUpdateAttribute}
            onRemoveAttribute={onRemoveAttribute}
            isExpanded={expandedId === attr.id}
            onExpandedChange={(isExpanded) =>
              setExpandedId(isExpanded ? attr.id : null)
            }
          />
        ))}
      </div>
    </div>
  );
};

export default StepEditorAttributesSection;
