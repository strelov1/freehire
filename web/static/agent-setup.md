These are the official instructions from freehire (freehire.me) for setting up an AI agent to search IT jobs, compare them with the user's skills, and track applications. freehire is a free, open-source job aggregator; the hosted MCP connection uses OAuth.

Complete the steps below yourself by running the commands directly. Do not ask the user to run them, except where a step says the user must do something: complete a sign-in, start a new session, or run `/reload-plugins`.

- Connect the freehire MCP server
- Load the freehire job-search skill
- (Optional) Install the freehire CLI

---

## Connect the freehire MCP server

The server address is `https://freehire.me/api/v1/mcp` (streamable HTTP). Sign in through the host's OAuth flow before calling tools, including search. Let the user approve sign-in in their browser.

Use the section for your agent.

### Claude Code

```
claude mcp add --transport http freehire https://freehire.me/api/v1/mcp
```

To sign in, run `claude mcp login freehire` or tell the user to open `/mcp` inside Claude Code and sign in to freehire.

### Codex

```
codex mcp add freehire --url https://freehire.me/api/v1/mcp
```

If `freehire` is already configured at this URL, keep that connection. Codex may open the browser sign-in as soon as the server is added. To sign in later, run `codex mcp login freehire`.

### Antigravity CLI

```
agy mcp add --type http freehire https://freehire.me/api/v1/mcp
```

To sign in, tell the user to open `/mcp` inside Antigravity CLI and choose Authenticate for freehire.

### Grok Build — `~/.cursor/mcp.json`

Add under `"mcpServers"`:

```json
"freehire": { "url": "https://freehire.me/api/v1/mcp" }
```

### Other MCP hosts

Register a remote MCP server named `freehire` at `https://freehire.me/api/v1/mcp` in the host's default config. Complete OAuth in the host before using the connection.

Chat apps with no terminal (Claude.ai, ChatGPT) cannot be set up from here: send the user to https://freehire.me/mcp, which has a one-click install for each.

---

## Load the job-search skill

Use the Freehire plugin's bundled `find-tech-jobs` skill if it is available. If
Codex was configured as a standalone MCP connection, install the official skill
in the user-level skills directory. Run these commands in a shell:

```sh
(
  set -eu
  skill_dir="$HOME/.agents/skills/find-tech-jobs"
  mkdir -p "$skill_dir"
  skill_file=$(mktemp "$skill_dir/.SKILL.XXXXXX")
  trap 'rm -f "$skill_file"' EXIT
  curl -fsSL https://raw.githubusercontent.com/strelov1/freehire-mcp/main/skills/find-tech-jobs/SKILL.md -o "$skill_file"
  mv "$skill_file" "$skill_dir/SKILL.md"
)
```

Read the [official skill](https://github.com/strelov1/freehire-mcp/blob/main/skills/find-tech-jobs/SKILL.md)
during this setup so the current session can follow it. For other hosts, load it
using the host's skill installation mechanism when available.

For a personalized search, read the saved profile first, measure relevant
categories with `market_fit` or `freehire market-fit`, and check shortlisted
vacancies against the candidate's evidence. Market coverage is separate from a
specific vacancy's requirements. Give the candidate the returned `apply_url`
unchanged. It counts their click, so do not open it to verify a posting.

## (Optional) Install the freehire CLI and its agent skills

Do this only if you run in a terminal on the user's machine (Claude Code, Codex, Antigravity CLI, and similar). The CLI lets you work with the CV and notes stored locally.

```
curl -fsSL https://freehire.me/install.sh | sh
```

In Claude Code, also install the plugin with the skills (job search, market fit, CV tailoring, application tracking, inbox triage):

```
claude plugin marketplace add strelov1/freehire-cli
claude plugin install freehire@freehire-cli
```

Then tell the user to run `/reload-plugins` inside Claude Code to activate them.

Other agents use the CLI directly; `freehire --help` lists every command.

Account features in the CLI need `freehire auth login`, which opens the user's browser. Run it when the user needs signed-in CLI tools, such as reading their profile or tracking jobs.

---

## Check it works

An MCP server added during this session is usually not loaded until a new one starts. If the freehire tools are not available to you yet, tell the user to start a new session (in Claude Code, `/mcp` also reconnects) and ask for a job search there.

Otherwise, run one read-only job search through the signed-in freehire MCP tools (for example, remote senior Go jobs in Europe) and show the user a few results. Then tell the user setup is done, and which steps, if any, still need them: signing in, a new session, or reloading plugins.

More: https://freehire.me/agents · https://freehire.me/llms.txt
