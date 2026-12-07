# n8n-nodes-morana-manifold

An [n8n](https://n8n.io) community node for Morana Manifold Research: ask a technical question from a workflow and get an answer from a hosted model.

Morana Manifold is made by Rift Root LLC. The node is MIT licensed. The service it calls is paid: you need a plan that includes Research (see https://manifold.riftroot.com/pricing).

## Installation

In n8n open **Settings > Community Nodes > Install** and enter `n8n-nodes-morana-manifold`. See the [n8n community nodes guide](https://docs.n8n.io/integrations/community-nodes/installation/).

## Operations

The **Morana Manifold Research** node has two operations:

| Operation | Does | Cost |
|---|---|---|
| Research | Answers one question (up to 8000 characters). Output: `answer`, `model`, `credits`. | One research credit |
| Credits | Returns the credits left. Output: `balance`. | Free |

## Credentials

Create a **Morana Manifold API** credential:

1. **Licence Key**: the key from your purchase email or the welcome page. It starts with `mml1.`.
2. **Base URL**: leave `https://manifold.riftroot.com` unless Rift Root LLC gave you another address.

Saving the credential tests it against your credit balance.

## Compatibility

n8n community nodes API version 1.

## Usage

Example workflow. Import it, then pick your credential on the node:

```json
{
  "nodes": [
    {
      "parameters": {},
      "name": "Manual Trigger",
      "type": "n8n-nodes-base.manualTrigger",
      "typeVersion": 1,
      "position": [0, 0]
    },
    {
      "parameters": { "operation": "research", "question": "When should a queue consumer be idempotent?" },
      "name": "Morana Manifold Research",
      "type": "n8n-nodes-morana-manifold.moranaManifoldResearch",
      "typeVersion": 1,
      "position": [220, 0]
    }
  ],
  "connections": {
    "Manual Trigger": { "main": [[{ "node": "Morana Manifold Research", "type": "main", "index": 0 }]] }
  }
}
```

With no credits left the node fails with `no_credits`. Turn on **Continue On Fail** to handle that case in the workflow.

## Resources

- [Connection guide](https://manifold.riftroot.com/docs/connectors)
- [Privacy](https://manifold.riftroot.com/privacy) and [terms](https://manifold.riftroot.com/terms)
- [Contact](https://riftroot.com/contact)

## Version history

- 0.1.0: first release, Research and Credits.
