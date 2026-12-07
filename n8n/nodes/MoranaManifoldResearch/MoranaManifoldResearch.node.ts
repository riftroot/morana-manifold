import type { IExecuteFunctions, INodeExecutionData, INodeType, INodeTypeDescription } from "n8n-workflow";
import { NodeApiError, NodeConnectionTypes } from "n8n-workflow";
import { buildRequest } from "./buildRequest";

export class MoranaManifoldResearch implements INodeType {
  description: INodeTypeDescription = {
    displayName: "Morana Manifold Research",
    name: "moranaManifoldResearch",
    icon: { light: "file:morana-manifold.svg", dark: "file:morana-manifold.dark.svg" },
    group: ["transform"],
    version: 1,
    subtitle: '={{$parameter["operation"]}}',
    description: "Ask Morana Manifold Research a technical question, or check your research credits",
    defaults: { name: "Morana Manifold Research" },
    inputs: [NodeConnectionTypes.Main],
    outputs: [NodeConnectionTypes.Main],
    usableAsTool: true,
    credentials: [{ name: "moranaManifoldApi", required: true }],
    properties: [
      {
        displayName: "Operation",
        name: "operation",
        type: "options",
        noDataExpression: true,
        default: "research",
        options: [
          { name: "Research", value: "research", description: "Ask a question (costs one credit)", action: "Ask a research question" },
          { name: "Credits", value: "credits", description: "Show the credits left", action: "Get the credits left" },
        ],
      },
      {
        displayName: "Question",
        name: "question",
        type: "string",
        typeOptions: { rows: 4 },
        default: "",
        required: true,
        displayOptions: { show: { operation: ["research"] } },
        description: "The question to research, up to 8000 characters",
      },
    ],
  };

  async execute(this: IExecuteFunctions): Promise<INodeExecutionData[][]> {
    const items = this.getInputData();
    const credentials = await this.getCredentials("moranaManifoldApi");
    const out: INodeExecutionData[] = [];
    for (let i = 0; i < items.length; i++) {
      try {
        const operation = this.getNodeParameter("operation", i) as string;
        const question = operation === "research" ? (this.getNodeParameter("question", i) as string) : undefined;
        const req = buildRequest(operation, credentials.baseUrl as string | undefined, question);
        const res = await this.helpers.httpRequestWithAuthentication.call(this, "moranaManifoldApi", req);
        out.push({ json: res as INodeExecutionData["json"], pairedItem: { item: i } });
      } catch (error) {
        if (this.continueOnFail()) {
          out.push({ json: { error: (error as Error).message }, pairedItem: { item: i } });
          continue;
        }
        throw error instanceof Error && "httpCode" in error ? new NodeApiError(this.getNode(), error as never, { itemIndex: i }) : error;
      }
    }
    return [out];
  }
}
