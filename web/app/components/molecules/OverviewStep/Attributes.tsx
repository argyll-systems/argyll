import React from "react";
import { AttributeSpec, Step } from "@/app/api";
import { useT } from "@/app/i18n";
import { formatCompactJSON } from "@/utils/jsonUtils";
import { getArgIcon } from "@/utils/iconRegistry";
import {
  getAttributeModifiers,
  getSortedAttributes,
  getSpecPreview,
  ROLE_ARG_TYPE,
} from "@/utils/stepUtils";
import ArgModifiers, {
  ARG_TYPE_TITLE_KEY,
} from "@/app/components/molecules/StepShared/ArgModifiers";
import SchemaInfo from "@/app/components/molecules/StepShared/SchemaInfo";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";
import PreviewValue from "./PreviewValue";

interface AttributesProps {
  step: Step;
  focusedAttributeName?: string | null;
  init?: Record<string, unknown[]>;
  missingInit?: Set<string>;
  linkedAttributes?: Set<string>;
  onHoverAttribute?: (name: string | null) => void;
}

const INIT_ROLES = new Set(["required", "optional"]);
const NO_MISSING = new Set<string>();
const PREVIEW_SEPARATOR = " · ";

const getMappingName = (spec: AttributeSpec): string | undefined =>
  (spec.required ?? spec.optional ?? spec.output)?.mapping?.name;

const Attributes: React.FC<AttributesProps> = ({
  step,
  focusedAttributeName = null,
  init,
  missingInit = NO_MISSING,
  linkedAttributes,
  onHoverAttribute,
}) => {
  const t = useT();
  const [hoveredName, setHoveredName] = React.useState<string | null>(null);

  const handleHover = (
    isLinked: boolean,
    name: string | null,
    e?: React.MouseEvent
  ) => {
    if (!isLinked || (e && e.buttons !== 0)) return;
    setHoveredName(name);
    onHoverAttribute?.(name);
  };
  const unifiedArgs = getSortedAttributes(step.attributes || {}).map(
    ({ name, spec }) => {
      const argType = ROLE_ARG_TYPE[spec.role];
      const initValue = INIT_ROLES.has(argType) ? init?.[name] : undefined;
      const isMissing =
        initValue === undefined &&
        argType === "required" &&
        missingInit.has(name);
      const valuePart =
        initValue !== undefined
          ? formatCompactJSON(initValue)
          : isMissing
            ? t("overviewStep.initMissing")
            : getSpecPreview(spec);
      const deadline = spec.optional?.deadline;
      const preview =
        [valuePart, deadline && `${deadline} ms`, getMappingName(spec)]
          .filter(Boolean)
          .join(PREVIEW_SEPARATOR) || undefined;

      return {
        name,
        argType,
        modifiers: getAttributeModifiers(spec),
        preview,
        isAbsent: isMissing,
      };
    }
  );

  if (unifiedArgs.length === 0) {
    return null;
  }

  return (
    <div
      className={`${styles.argsSection} step-args-section`}
      data-testid="step-args"
    >
      {unifiedArgs.map((arg) => {
        const { Icon, className } = getArgIcon(arg.argType);
        const key = `${arg.argType}-${arg.name}`;
        const isLinked = linkedAttributes?.has(arg.name) ?? false;
        const isHovered = hoveredName === arg.name;
        const isFocused =
          isLinked && focusedAttributeName === arg.name && !isHovered;
        const focusDirectionClass = isFocused
          ? arg.argType === "output"
            ? styles.argItemFocusedOutput
            : styles.argItemFocusedInput
          : "";

        return (
          <div
            key={key}
            onMouseEnter={(e) => handleHover(isLinked, arg.name, e)}
            onMouseLeave={() => handleHover(isLinked, null)}
            className={`${styles.argItem} ${
              isFocused ? styles.argItemFocused : ""
            } ${focusDirectionClass}`}
            data-arg-type={arg.argType}
            data-arg-name={arg.name}
          >
            <span className={styles.argName}>
              <span title={t(ARG_TYPE_TITLE_KEY[arg.argType])}>
                <Icon className={className} />
              </span>
              <span className={styles.argNameText} title={arg.name}>
                {arg.name}
              </span>
              <ArgModifiers modifiers={arg.modifiers} t={t} />
              <SchemaInfo name={arg.name} />
            </span>
            {arg.preview && (
              <PreviewValue
                value={arg.preview}
                title={t(ARG_TYPE_TITLE_KEY[arg.argType])}
                icon={<Icon className={`${className} ${styles.tooltipIcon}`} />}
                isAbsent={arg.isAbsent}
              />
            )}
          </div>
        );
      })}
    </div>
  );
};

export default React.memo(Attributes);
