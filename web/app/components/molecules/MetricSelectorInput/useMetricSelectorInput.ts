import React from "react";
import { METRIC_SELECTORS } from "@/app/api";
import { useT } from "@/app/i18n";
import { PRESET_CUSTOM } from "@/app/components/molecules/PresetSelectInput";

export interface MetricSelectorInputOptions {
  script?: string;
  onScriptChange: (script: string) => void;
}

export const useMetricSelectorInput = ({
  script = "",
  onScriptChange,
}: MetricSelectorInputOptions) => {
  const t = useT();
  const [isCustom, setIsCustom] = React.useState(
    () => !!script && !METRIC_SELECTORS.some((sel) => sel === script)
  );

  const presets = METRIC_SELECTORS.map((sel) => ({
    value: sel,
    label: t(`stepEditor.metricSelector.${sel}`),
  }));

  const handlePresetChange = (value: string) => {
    setIsCustom(value === PRESET_CUSTOM);
    if (value === PRESET_CUSTOM) return;
    onScriptChange(value);
  };

  return { isCustom, script, presets, handlePresetChange };
};
