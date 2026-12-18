import React from "react";
import { ExecutionPlan, Step } from "@/app/api";
import { useT } from "@/app/i18n";
import { IconStepTypeScript } from "@/utils/iconRegistry";
import ScriptConfigEditor from "./ScriptConfigEditor";
import { useAttributeCompletions } from "./useAttributeCompletions";
import StepEditorAgentConfiguration from "./StepEditorAgentConfiguration";
import StepEditorFlowConfiguration from "./StepEditorFlowConfiguration";
import StepEditorHttpConfiguration from "./StepEditorHttpConfiguration";
import formStyles from "./StepEditorForm.module.css";
import { useStepEditorForm } from "./useStepEditorForm";

interface StepEditorTypeConfigurationProps {
  form: ReturnType<typeof useStepEditorForm>;
  steps: Step[];
  flowPreview: ExecutionPlan | null;
}

const StepEditorTypeConfiguration: React.FC<
  StepEditorTypeConfigurationProps
> = ({ form, steps, flowPreview }) => {
  const t = useT();
  const { scriptCompletions, fieldSchemas } = useAttributeCompletions(
    form.attributes
  );

  switch (form.stepType) {
    case "script":
      return (
        <ScriptConfigEditor
          Icon={IconStepTypeScript}
          label={t("stepEditor.scriptLabel")}
          completions={scriptCompletions}
          fieldSchemas={fieldSchemas}
          value={form.script}
          onChange={form.setScript}
          language={form.scriptLanguage}
          onLanguageChange={form.setScriptLanguage}
          containerClassName={formStyles.scriptEditorContainer}
        />
      );
    case "agent":
      return (
        <StepEditorAgentConfiguration
          agent={form.agent}
          setAgent={form.setAgent}
        />
      );
    case "flow":
      return (
        <StepEditorFlowConfiguration
          flowGoals={form.flowGoals}
          flowSpaceId={form.flowSpaceId}
          previewPlan={flowPreview}
          setFlowGoals={form.setFlowGoals}
          setFlowSpaceId={form.setFlowSpaceId}
          stepId={form.stepId}
          steps={steps}
        />
      );
    default:
      return (
        <StepEditorHttpConfiguration
          endpoint={form.endpoint}
          httpMethod={form.httpMethod}
          httpMode={form.httpMode}
          healthCheck={form.healthCheck}
          compensate={form.compensate}
          compensateMethod={form.compensateMethod}
          compensateTimeout={form.compensateTimeout}
          compensateMode={form.compensateMode}
          setCompensateMode={form.setCompensateMode}
          httpTimeout={form.httpTimeout}
          handling={form.handling}
          stepType={form.stepType}
          setEndpoint={form.setEndpoint}
          setHttpMethod={form.setHttpMethod}
          setHttpMode={form.setHttpMode}
          setHealthCheck={form.setHealthCheck}
          setCompensate={form.setCompensate}
          setCompensateMethod={form.setCompensateMethod}
          setCompensateTimeout={form.setCompensateTimeout}
          setHttpTimeout={form.setHttpTimeout}
        />
      );
  }
};

export default StepEditorTypeConfiguration;
