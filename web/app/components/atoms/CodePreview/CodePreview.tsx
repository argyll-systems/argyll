import React from "react";
import TooltipSection from "@/app/components/atoms/TooltipSection";
import tooltipStyles from "@/app/components/atoms/TooltipSection/TooltipSection.module.css";
import { useT } from "@/app/i18n";

export const previewLines = (code: string, maxLines: number) => {
  const lines = code.split("\n");
  return {
    preview: lines.slice(0, maxLines).join("\n"),
    lineCount: lines.length,
  };
};

const MAX_PREVIEW_LINES = 10;

interface CodePreviewProps {
  title: string;
  icon?: React.ReactNode;
  code: string;
}

const CodePreview: React.FC<CodePreviewProps> = ({ title, icon, code }) => {
  const t = useT();
  const { preview, lineCount } = previewLines(code, MAX_PREVIEW_LINES);
  return (
    <TooltipSection title={title} labelIcon={icon}>
      <div className={tooltipStyles.valueCode}>
        {preview}
        {lineCount > MAX_PREVIEW_LINES && (
          <div className={tooltipStyles.codeMore}>
            {t("codePreview.moreLines", {
              count: lineCount - MAX_PREVIEW_LINES,
            })}
          </div>
        )}
      </div>
    </TooltipSection>
  );
};

export default CodePreview;
