| **Input Modalities** | **Output Modalities** |
| --- | --- |
| ![supported](icon-yes.png) Image | ![not-supported](icon-no.png) Image |
| ![supported](icon-yes.png) Text | ![supported](icon-yes.png) Text |

| **Messages** | **Responses** | **Converse** | **Invoke** |
| --- | --- | --- | --- |
| ![supported](icon-yes.png) | ![not-supported](icon-no.png) | ![supported](icon-yes.png) | ![supported](icon-yes.png) |
| **Endpoint** | **Model ID** | **In-Region endpoint URL** | **Geo inference ID** | **Global inference ID** |
| bedrock-runtime | anthropic.claude-opus-5 | N/A | `us.anthropic.claude-opus-5`<br />`eu.anthropic.claude-opus-5` | global.anthropic.claude-opus-5 |
| bedrock-mantle | anthropic.claude-opus-5 | https://example | N/A | N/A |
+ **Reasoning:** Supported (effort level configurable — low, medium, high; default: medium)
![supported](icon-yes.png) [Client-side tool calling](tool-use.html)
Prompts that exceed 100,000 tokens are billed at higher rates.
