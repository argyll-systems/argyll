import React from "react";
import { Position, NodeProps } from "@xyflow/react";
import { Step } from "@/app/api";
import Widget from "./Widget";
import InvisibleHandle from "@/app/components/atoms/InvisibleHandle";
import { useNodeData, FlowExecutionData } from "./useNodeData";
import { useNodeHandles } from "@/app/hooks/useNodeHandles";

interface NodeData extends FlowExecutionData {
  step: Step;
  selected?: boolean;
  isGoalStep?: boolean;
  isStartingPoint?: boolean;
  isOutsideGoalScope?: boolean;
}

const Node: React.FC<NodeProps> = ({ id, data }) => {
  const nodeData = data as unknown as NodeData;
  const { step, flowData } = nodeData;
  const { execution, resolved, satisfied, defaulted, compensationByAttribute } =
    useNodeData(step, nodeData);

  const { widgetRef, allHandles, summaryInputTop, summaryOutputTop } =
    useNodeHandles(id, step);

  return (
    <div>
      <InvisibleHandle
        id="summary-input"
        type="target"
        position={Position.Left}
        argName="summary"
        top={summaryInputTop}
      />
      <InvisibleHandle
        id="summary-output"
        type="source"
        position={Position.Right}
        argName="summary"
        top={summaryOutputTop}
      />
      {allHandles.map((handle) => (
        <InvisibleHandle
          key={handle.id}
          id={handle.id}
          type={handle.handleType === "output" ? "source" : "target"}
          position={
            handle.handleType === "output" ? Position.Right : Position.Left
          }
          top={handle.top}
          argName={handle.argName}
        />
      ))}

      <div ref={widgetRef}>
        <Widget
          step={step}
          selected={nodeData.selected ?? false}
          mode="diagram"
          className={[
            nodeData.isGoalStep && "goal",
            nodeData.isStartingPoint && "start-point",
            nodeData.isOutsideGoalScope && "grayed-out",
          ]
            .filter(Boolean)
            .join(" ")}
          execution={execution}
          satisfiedArgs={satisfied}
          availableArgs={resolved}
          defaultedArgs={defaulted}
          compensationByAttribute={compensationByAttribute}
          attributeProvenance={nodeData.provenance}
          flowId={flowData?.id}
        />
      </div>
    </div>
  );
};

export default React.memo(Node);
