# Connect Morana Manifold to Claude, ChatGPT and n8n

Morana Manifold Research runs as a hosted MCP server at `https://manifold.riftroot.com/mcp`. You need a Morana Manifold plan that includes Research (Solo, Pro or Team) and the licence key from your purchase email or the welcome page. Each research question costs one credit; the `credits` tool shows what is left. When credits run out, buy a pack at https://manifold.riftroot.com/pricing.

Sign-in uses OAuth. You paste your licence key once on a Morana Manifold page, approve the connection, and the app receives its own short-lived token. The app never sees your licence key.

## Claude

1. Open Claude, then Settings, then Connectors.
2. Choose Add custom connector.
3. Name it "Morana Manifold" and enter the URL `https://manifold.riftroot.com/mcp`.
4. Choose Connect. A Morana Manifold page opens: paste your licence key, choose Continue, check the address you will be sent back to, then choose Allow.
5. In a chat, enable the connector and ask a question. Claude calls the `research` tool; the answer names the model and the credits left.

To disconnect, remove the connector in Settings. To revoke access for good, contact Rift Root LLC.

## ChatGPT

Connectors for MCP servers are available in ChatGPT developer mode.

1. Open ChatGPT, then Settings, then Connectors, then Advanced, and turn on Developer mode.
2. Choose Create (add a connector), name it "Morana Manifold", and enter the URL `https://manifold.riftroot.com/mcp`.
3. Set authentication to OAuth. ChatGPT registers itself automatically; no client ID or secret is needed.
4. Choose Create. A Morana Manifold page opens: paste your licence key, choose Continue, then Allow.
5. In a chat, add the connector from the tools menu and ask a question.

## n8n

The community node `n8n-nodes-morana-manifold` adds a "Morana Manifold Research" node with two operations: Research (one question, one credit) and Credits (the balance).

1. In n8n open Settings, then Community Nodes, then Install, and enter `n8n-nodes-morana-manifold`.
2. Create a credential of type "Morana Manifold API": paste your licence key. Leave Base URL as `https://manifold.riftroot.com` unless Rift Root LLC gave you another address.
3. Add the "Morana Manifold Research" node to a workflow, pick the credential, choose Research and set Question (up to 8000 characters). The output holds `answer`, `model` and `credits`.
4. With no credits the node fails with `no_credits`; turn on Continue On Fail to route that case in the workflow.

## Troubleshooting

- "No credits": in Claude and ChatGPT the answer is a tool error saying no research credits are left; add a pack at https://manifold.riftroot.com/pricing. A failed research call gives its credit back.
- Sign-in page says the licence was not accepted: copy the whole key, starting with `mml1.`; keys expire when the plan ends, and a revoked key is refused.
- The tool list is empty: your plan does not include Research.
