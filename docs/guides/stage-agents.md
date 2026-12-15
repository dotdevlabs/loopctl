# Stage agents

Each stage of a task runs with an agent. You can choose the agent per stage for the whole account or for one project. The stages are `proposed`, `planning`, `implementing`, `documenting`, `verifying` and `reviewing`.

## Account stage agents

```bash
loopctl stage-agents list
loopctl stage-agents set planning <agent-id>
loopctl stage-agents clear planning
```

`set` and `clear` are for account owners; the API answers 403 to anyone else. An unknown agent gives 422 and an unknown stage gives 404; the API message is printed. `clear` also succeeds when the stage has no agent. A stage without an agent is not listed.

## Project stage agents

```bash
loopctl projects stage-agents list <project-id>
loopctl projects stage-agents set <project-id> implementing <agent-id>
loopctl projects stage-agents clear <project-id> implementing
```

## Default agent of a project

```bash
loopctl projects create --name "Daybreak" --platform rails --repo acme/daybreak --default-agent-id <agent-id>
loopctl projects update <project-id> --default-agent-id <agent-id>
loopctl projects update <project-id> --clear-default-agent
```

`projects list`, `get`, `create` and `update` show `DEFAULT_AGENT` and `FALLBACK_AGENT`.

## Which agent does a stage get?

```bash
loopctl projects resolved-agents <project-id>
```

The output has one row per stage with the agent id and the level that gives it:

- `project`: a stage agent of the project, or the default agent of the project.
- `account`: a stage agent of the account.
- `fallback`: the default agent of the account (`loopctl agents default`).

Pipeline stages with their own agent (`loopctl pipelines stages update --agent-id`) are not part of this list.

Every command supports `--json`; `set` and `clear` support `--dry-run`.
