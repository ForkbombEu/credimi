Use the Svelte MCP server, when it is available, for Svelte 5 and SvelteKit documentation and for checking Svelte code:

## Svelte MCP tools:

### 1. list-sections

Lists all documentation sections with their titles, use_cases and paths. Use it to find the sections a Svelte or SvelteKit task needs when you don't already know them.

### 2. get-documentation

Retrieves the full content of one or more documentation sections. Fetch the sections whose use_cases match the task.

### 3. svelte-autofixer

Analyzes Svelte code and returns issues and suggestions. Run it on Svelte code you write or change, and again after fixing what it reports, until it reports no issues.

### 4. playground-link

Generates a Svelte Playground link with the provided code.
After completing the code, ask the user if they want a playground link. Only call this tool after user confirmation and NEVER if code was written to files in their project.

## Architecture

See root `AGENTS.md` for system architecture, Temporal/PocketBase, pipelines, and the mobile device semaphore queue.
