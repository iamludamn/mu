# Use the Mu HTML guide over MCP

[Connect Mu MCP](../README.md#connect-an-mcp-client) and ask for a specific change, for example “Use Mu’s HTML guide to compare these metrics in Report.md. Keep the surrounding paragraphs.” Ordinary Markdown edits need no guide. Reads of the guide never open a note, mark a comment as read, execute the bundled script or grant permission to write.

## Choose a discovery path

- **Skills over MCP**. The Go HTTP server and stdio helper implement the [Beta Skills extension](https://modelcontextprotocol.io/extensions/skills/overview). A compatible host can offer `mu-html` directly. In a supported Claude Code session with the server named `mu`, try `/mu:mu-html`. Host approval and organization settings still apply.
- **Resources**. List resources and read `skill://mu-html/SKILL.md`. Resolve links such as `references/blocks.md` relative to this URI. A resource read supplies text. Only a host's skill loader can activate a skill.
- **Tools**. Ask the agent to call `read_mu_html_guide` with `{}`, then fetch only what the task needs. Use `{"file":"references/blocks.md"}` for layouts or `{"file":"references/mail-delivery.md"}` for UML examples. The write tools advertise the guide without adding its contents to every turn.
- **Prompts**. MCP prompts are user-invoked templates. Mu does not register a separate prompt for this guide.

The Worker exposes resources and the tool under its existing OAuth read scope. Its pinned SDK negotiates through MCP 2025-11-25. The Go transports also support native discovery on 2026-07-28. Upgrade each endpoint you use and reconnect to refresh capabilities. The stdio helper needs its normal profile, but serves its own bundled copy offline. Use matching builds for identical content. A local skill installation is optional. If you already installed one, select the Mu server as the source to avoid using a stale copy.

## Protocol check

With a 2026-07-28 client, send the [required request metadata](https://modelcontextprotocol.io/specification/2026-07-28/basic/index#_meta) and use these methods in order.

1. Check `server/discover` for `capabilities.resources` and `capabilities.extensions["io.modelcontextprotocol/skills"]`.
2. Call `skills/list`, then `skills/get` with `{"uri":"skill://mu-html/SKILL.md"}`. Both return the same metadata and a complete manifest. No directory read is required or advertised.
3. Call `resources/read` with the URI of each required file. Verify the UTF-8 byte length and SHA-256 digest against the manifest. The five files come from [skills/mu-html](../skills/mu-html). Only explicit build inputs are readable, including the measurement script as text.
4. For older clients check `resources/list`, `resources/read` or `tools/list` and `tools/call` instead. Guide reads work independently of the note editing tools.

## Client support checked December 2026

| Client | Documented behavior |
| --- | --- |
| [Claude Code](https://code.claude.com/docs/en/mcp#where-mcp-skills-are-supported) | Public beta from 2.1.331 with model, connection and policy restrictions. Includes eligible local Desktop Code sessions. Desktop connectors, extensions and servers from `claude_desktop_config.json` are excluded there. [Resource mentions and prompt commands](https://code.claude.com/docs/en/mcp#use-mcp-resources) are separate. |
| [Claude Desktop chat](https://support.claude.com/en/articles/10949351-getting-started-with-local-mcp-servers-on-claude-desktop) | Local server tools are documented. Native discovery in ordinary chat is unconfirmed. |
| [VS Code Copilot](https://code.visualstudio.com/updates/v1_147/#_skills-over-mcp) | Enabled by default in 1.147. The [integration guide](https://code.visualstudio.com/api/extension-guides/ai/mcp) describes limits on resource browsing and prompt completion in Copilot sessions. |
| [Cursor](https://cursor.com/docs/context/mcp) | Tools, resources and prompts documented. Native discovery unconfirmed. |
| [Codex](https://developers.openai.com/codex/app-server) | App Server exposes MCP tool and resource discovery and resource reads. Individual interfaces may differ. |
| [ChatGPT](https://developers.openai.com/plugins/build/mcp-server) | Use the tool if available. [Plugin skills](https://developers.openai.com/plugins/concepts/skills) can be packaged separately. |

The [MCP matrix](https://modelcontextprotocol.io/extensions/client-matrix) marks ChatGPT as partial. The [working group implementation notes](https://github.com/modelcontextprotocol/ext-skills/blob/main/docs/implementations.md) report a rollback of submission-time import and list ChatGPT and Codex as planned. Treat native discovery in both as unconfirmed. These are documentation findings, not end-to-end tests of those products.
