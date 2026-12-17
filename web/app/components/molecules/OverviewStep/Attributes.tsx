import React from "react";
import { AttributeSpec, Step } from "@/app/api";
import StepSection from "@/app/components/atoms/StepSection";
import { useT } from "@/app/i18n";
import { formatCompactJSON, formatJSON } from "@/utils/jsonUtils";
import { getArgIcon } from "@/utils/iconRegistry";
import {
  getAttributeModifiers,
  getSortedAttributes,
  getSpecPreview,
  ROLE_ARG_TYPE,
} from "@/utils/stepUtils";
import { ARG_TYPE_TITLE_KEY } from "@/app/components/molecules/StepShared/ArgModifiers";
import ArgName from "@/app/components/molecules/StepShared/ArgName";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";
import AttributeValuePreview from "./AttributeValuePreview";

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
      const extras = [deadline && `${deadline} ms`, getMappingName(spec)];
      const preview =
        [valuePart, ...extras].filter(Boolean).join(PREVIEW_SEPARATOR) ||
        undefined;
      const code = [
        initValue !== undefined ? formatJSON(initValue) : valuePart,
        ...extras,
      ]
        .filter(Boolean)
        .join("\n");

      return {
        name,
        argType,
        modifiers: getAttributeModifiers(spec),
        preview,
        code,
        isAbsent: isMissing,
      };
    }
  );

  if (unifiedArgs.length === 0) {
    return null;
  }

  return (
    <StepSection className="step-args-section" data-testid="step-args">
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
            <ArgName
              name={arg.name}
              argType={arg.argType}
              modifiers={arg.modifiers}
            />
            {arg.preview && (
              <AttributeValuePreview
                value={arg.preview}
                code={arg.code}
                title={t(ARG_TYPE_TITLE_KEY[arg.argType])}
                icon={<Icon className={className} />}
                isAbsent={arg.isAbsent}
              />
            )}
          </div>
        );
      })}
    </StepSection>
  );
};

export default React.memo(Attributes);
