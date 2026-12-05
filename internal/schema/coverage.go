package schema

// OperationKey uniquely identifies an API operation.
type OperationKey struct {
	Method string // uppercase HTTP method
	Path   string // loopctl template path (":param" style)
}

// OperationCoverage declares how loopctl covers one spec operation.
type OperationCoverage struct {
	// Command is the loopctl command path, e.g. "tasks comments create".
	Command string
	// QueryParams lists the query parameters this command actually sends.
	// Must be a subset of what the spec declares for this operation.
	QueryParams []string
	// Paginated is true when the command follows links.next pagination.
	Paginated bool
}

// Covered maps every loopctl-covered operation to its coverage metadata.
// Adding a new loopctl command requires a new entry here.
var Covered = map[OperationKey]OperationCoverage{
	{Method: "GET", Path: "/api/billing/funding_envelope"}:                               {Command: "topup"},
	{Method: "POST", Path: "/api/billing/topups"}:                                        {Command: "topup"},
	{Method: "GET", Path: "/api/billing/pending_purchases/:id"}:                          {Command: "topup"},
	{Method: "POST", Path: "/api/registrations"}:                                         {Command: "onboard"},
	{Method: "GET", Path: "/api/platforms"}:                                              {Command: "platforms list", Paginated: true},
	{Method: "GET", Path: "/api/agent_sizes"}:                                            {Command: "agent-sizes list", Paginated: true},
	{Method: "GET", Path: "/api/platforms/:id"}:                                          {Command: "platforms get"},
	{Method: "GET", Path: "/api/agents"}:                                                 {Command: "agents list", Paginated: true},
	{Method: "GET", Path: "/api/agents/:id"}:                                             {Command: "agents get"},
	{Method: "GET", Path: "/api/credential_sets"}:                                        {Command: "credentials list"},
	{Method: "GET", Path: "/api/credential_sets/:id"}:                                    {Command: "credentials get"},
	{Method: "PATCH", Path: "/api/agents/:id"}:                                           {Command: "agents update"},
	{Method: "GET", Path: "/api/default_agent"}:                                          {Command: "agents default"},
	{Method: "PATCH", Path: "/api/default_agent"}:                                        {Command: "agents set-default"},
	{Method: "GET", Path: "/api/stage_agent_assignments"}:                                {Command: "stage-agents list"},
	{Method: "PATCH", Path: "/api/stage_agent_assignments/:stage"}:                       {Command: "stage-agents set"},
	{Method: "DELETE", Path: "/api/stage_agent_assignments/:stage"}:                      {Command: "stage-agents clear"},
	{Method: "GET", Path: "/api/projects/:project_id/stage_agent_assignments"}:           {Command: "projects stage-agents list"},
	{Method: "PATCH", Path: "/api/projects/:project_id/stage_agent_assignments/:stage"}:  {Command: "projects stage-agents set"},
	{Method: "DELETE", Path: "/api/projects/:project_id/stage_agent_assignments/:stage"}: {Command: "projects stage-agents clear"},
	{Method: "GET", Path: "/api/projects/:project_id/resolved_agents"}:                   {Command: "projects resolved-agents"},
	{Method: "POST", Path: "/api/balance_credits"}:                                       {Command: "account credit"},
	{Method: "GET", Path: "/api/usage"}:                                                  {Command: "usage", QueryParams: []string{"from", "to"}},
	{Method: "GET", Path: "/api/tasks/:task_id/containers"}:                              {Command: "tasks containers", Paginated: true},
	{Method: "GET", Path: "/api/task_kinds"}:                                             {Command: "task-kinds list", Paginated: true},
	{Method: "POST", Path: "/api/task_kinds"}:                                            {Command: "task-kinds create"},
	{Method: "PATCH", Path: "/api/task_kinds/:id"}:                                       {Command: "task-kinds update"},
	{Method: "GET", Path: "/api/pipelines"}:                                              {Command: "pipelines list", Paginated: true},
	{Method: "POST", Path: "/api/pipelines"}:                                             {Command: "pipelines create"},
	{Method: "GET", Path: "/api/pipelines/:id"}:                                          {Command: "pipelines get"},
	{Method: "PATCH", Path: "/api/pipelines/:id"}:                                        {Command: "pipelines update"},
	{Method: "PATCH", Path: "/api/pipelines/:pipeline_id/stages/:id"}:                    {Command: "pipelines stages update"},
	{Method: "GET", Path: "/api/projects"}:                                               {Command: "projects list", Paginated: true},
	{Method: "POST", Path: "/api/projects"}:                                              {Command: "projects create"},
	{Method: "GET", Path: "/api/projects/:id"}:                                           {Command: "projects get"},
	{Method: "PATCH", Path: "/api/projects/:id"}:                                         {Command: "projects update"},
	{Method: "GET", Path: "/api/tasks"}:                                                  {Command: "tasks list", QueryParams: []string{"project_id"}, Paginated: true},
	{Method: "POST", Path: "/api/tasks"}:                                                 {Command: "tasks create"},
	{Method: "GET", Path: "/api/tasks/:id"}:                                              {Command: "tasks get"},
	{Method: "PATCH", Path: "/api/tasks/:id"}:                                            {Command: "tasks update"},
	{Method: "POST", Path: "/api/tasks/:task_id/cancellation"}:                           {Command: "tasks cancel"},
	{Method: "POST", Path: "/api/tasks/:task_id/unblock"}:                                {Command: "tasks unblock"},
	{Method: "POST", Path: "/api/tasks/:task_id/gate_approval"}:                          {Command: "tasks approve"},
	{Method: "GET", Path: "/api/tasks/:task_id/activities"}:                              {Command: "tasks watch (internal poll)", Paginated: true},
	{Method: "POST", Path: "/api/tasks/:task_id/comments"}:                               {Command: "tasks comments create"},
	{Method: "GET", Path: "/api/tasks/:task_id/todos"}:                                   {Command: "tasks todos list", QueryParams: []string{"stage_name"}, Paginated: true},
	{Method: "POST", Path: "/api/tasks/:task_id/todos"}:                                  {Command: "tasks todos create"},
	{Method: "PATCH", Path: "/api/tasks/:task_id/todos/:id"}:                             {Command: "tasks todos update"},
	{Method: "GET", Path: "/api/account_pipeline_defaults"}:                              {Command: "task-kinds list-default-pipelines", Paginated: true},
	{Method: "PATCH", Path: "/api/account_pipeline_defaults/:kind"}:                      {Command: "task-kinds set-default-pipeline"},
	{Method: "DELETE", Path: "/api/account_pipeline_defaults/:kind"}:                     {Command: "task-kinds clear-default-pipeline"},
	{Method: "GET", Path: "/api/tasks/:task_id/recordings"}:                              {Command: "tasks recordings list", Paginated: true},
	{Method: "GET", Path: "/api/tasks/:task_id/recordings/:id"}:                          {Command: "tasks recordings get"},
	{Method: "GET", Path: "/api/tasks/:task_id/recordings/:recording_id/content"}:        {Command: "tasks recordings content"},
	{Method: "GET", Path: "/api/tasks/:task_id/comments"}:                                {Command: "tasks comments list", Paginated: true},
	{Method: "GET", Path: "/api/tasks/:task_id/transitions"}:                             {Command: "tasks transitions list", Paginated: true},
	{Method: "GET", Path: "/api/environments"}:                                           {Command: "environments list", Paginated: true},
	{Method: "POST", Path: "/api/environments"}:                                          {Command: "environments create"},
	{Method: "GET", Path: "/api/environments/:id"}:                                       {Command: "environments get"},
	{Method: "PATCH", Path: "/api/environments/:id"}:                                     {Command: "environments update"},
	{Method: "GET", Path: "/api/environments/:environment_id/entries"}:                   {Command: "environments entries list", Paginated: true},
	{Method: "POST", Path: "/api/environments/:environment_id/entries"}:                  {Command: "environments entries add"},
	{Method: "PATCH", Path: "/api/environments/:environment_id/entries/:id"}:             {Command: "environments entries change"},
	{Method: "DELETE", Path: "/api/environments/:environment_id/entries/:id"}:            {Command: "environments entries remove"},
}

// Excluded maps operations intentionally not covered by loopctl with the reason.
// These are server-internal, UI-only, container-internal, or otherwise not agent-facing.
var Excluded = map[OperationKey]string{
	{Method: "POST", Path: "/api/codex_token_refresh"}:                                                                     "session infrastructure coordinates credential delivery and has no interactive CLI use",
	{Method: "POST", Path: "/api/agent_sessions/:agent_session_id/comment_deliveries"}:                                     "container-internal: agent session receives waiting steering comments",
	{Method: "POST", Path: "/api/agent_sessions/:agent_session_id/codex_refresh"}:                                          "container-internal: agent session refreshes provider credentials",
	{Method: "POST", Path: "/api/agent_sessions/:agent_session_id/authentication_failure"}:                                 "container-internal: agent session reports authentication failure",
	{Method: "POST", Path: "/api/agent_sessions/:agent_session_id/agy_login"}:                                              "container-internal: agent container saves its Antigravity sign-in session",
	{Method: "POST", Path: "/api/agent_sessions/:agent_session_id/grok_login"}:                                             "container-internal: agent container saves its Grok sign-in session",
	{Method: "POST", Path: "/api/credential_device_authorizations/:credential_device_authorization_id/authorization_code"}: "container-internal: the temporary Antigravity sign-in container submits its authorization code",

	{Method: "GET", Path: "/api/github/repository_creations/:id"}:           "GitHub repository creation polling is not implemented in loopctl",
	{Method: "GET", Path: "/api/global_prompt"}:                             "platform-admin global prompt configuration; not yet implemented in loopctl",
	{Method: "PATCH", Path: "/api/global_prompt"}:                           "platform-admin global prompt configuration; not yet implemented in loopctl",
	{Method: "GET", Path: "/status"}:                                        "server health probe; not agent-facing",
	{Method: "PATCH", Path: "/api/containers/:id"}:                          "container-internal: agent container self-reports its own status",
	{Method: "POST", Path: "/api/pipelines/:pipeline_id/clone"}:             "not yet implemented in loopctl",
	{Method: "POST", Path: "/api/pipelines/:pipeline_id/stages"}:            "loopctl appends stages through the pipeline PATCH operation",
	{Method: "GET", Path: "/api/tasks/:id/logs"}:                            "Loki log streaming; not yet implemented in loopctl",
	{Method: "POST", Path: "/api/tasks/:task_id/recordings"}:                "recording upload; not yet implemented in loopctl",
	{Method: "GET", Path: "/api/tasks/:task_id/images/:id"}:                 "binary image serve; web-UI-only",
	{Method: "POST", Path: "/api/tasks/:task_id/stage_completion"}:          "called by loopcontrol agent infrastructure, not a direct loopctl user command",
	{Method: "POST", Path: "/api/tasks/:task_id/bootstrap_failure"}:         "container-internal: agent container reports bootstrap failures",
	{Method: "POST", Path: "/api/tasks/:task_id/pull_request"}:              "called by loopcontrol agent infrastructure, not a direct loopctl user command",
	{Method: "POST", Path: "/api/tasks/:task_id/prompt_sync"}:               "container-internal: agent container syncs prompt hash",
	{Method: "GET", Path: "/api/tasks/:task_id/comments/:id"}:               "single-comment fetch; not yet implemented in loopctl",
	{Method: "POST", Path: "/api/tasks/:task_id/restart"}:                   "ops operation; not yet implemented in loopctl",
	{Method: "GET", Path: "/api/github/organizations"}:                      "used by web UI repo picker; not loopctl-facing",
	{Method: "GET", Path: "/api/github/organizations/:org/repositories"}:    "used by web UI repo picker; not loopctl-facing",
	{Method: "GET", Path: "/api/github/repositories"}:                       "used by web UI repo picker; not loopctl-facing",
	{Method: "POST", Path: "/api/github/repositories"}:                      "used by web UI repo creation flow; not loopctl-facing",
	{Method: "GET", Path: "/api/github/repositories/:owner/:repo/branches"}: "used by web UI branch picker; not loopctl-facing",
	{Method: "GET", Path: "/api/billing/topup_packages"}:                    "not yet implemented in loopctl",
	// New in API v0.2.0 — agent-session and machine-event infrastructure.
	{Method: "PATCH", Path: "/api/credential_device_authorizations/:id"}:    "device-auth pod internal; not an account API token endpoint",
	{Method: "GET", Path: "/api/events"}:                                    "machine-event replay; not yet implemented in loopctl",
	{Method: "GET", Path: "/api/tasks/:task_id/events"}:                     "task machine-event replay; not yet implemented in loopctl",
	{Method: "POST", Path: "/api/containers/:container_id/agent_sessions"}:  "container-internal: agent container registers its own session",
	{Method: "PATCH", Path: "/api/agent_sessions/:id"}:                      "container-internal: agent session lifecycle management",
	{Method: "PATCH", Path: "/api/agent_sessions/:agent_session_id/stream"}: "container-internal: agent session transcript stream",
	{Method: "GET", Path: "/api/me"}:                                        "token identity lookup; not yet implemented in loopctl",
	// New in API v0.2.0 — credential capacity and container capacity snapshots.
	{Method: "POST", Path: "/api/containers/:container_id/provider_capacity_snapshots"}: "container-internal: agent container records provider capacity observations",
}
