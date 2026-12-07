import type { IAuthenticateGeneric, ICredentialTestRequest, ICredentialType, Icon, INodeProperties } from "n8n-workflow";

export const DEFAULT_BASE_URL = "https://manifold.riftroot.com";

export class MoranaManifoldApi implements ICredentialType {
  name = "moranaManifoldApi";
  displayName = "Morana Manifold API";
  documentationUrl = "https://manifold.riftroot.com/docs/connectors";
  icon: Icon = {
    light: "file:../nodes/MoranaManifoldResearch/morana-manifold.svg",
    dark: "file:../nodes/MoranaManifoldResearch/morana-manifold.dark.svg",
  };
  properties: INodeProperties[] = [
    {
      displayName: "Licence Key",
      name: "licenceKey",
      type: "string",
      typeOptions: { password: true },
      default: "",
      required: true,
      description: "Your Morana Manifold licence key (it starts with mml1.)",
    },
    {
      displayName: "Base URL",
      name: "baseUrl",
      type: "string",
      default: DEFAULT_BASE_URL,
      description: "Change only if Rift Root LLC gave you a different address",
    },
  ];

  authenticate: IAuthenticateGeneric = {
    type: "generic",
    properties: { headers: { Authorization: "=Bearer {{$credentials.licenceKey}}" } },
  };

  test: ICredentialTestRequest = {
    request: { baseURL: "={{$credentials.baseUrl}}", url: "/v1/credits" },
  };
}
