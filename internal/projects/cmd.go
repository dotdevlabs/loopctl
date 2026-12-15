// Package projects implements the "projects" resource commands for loopctl.
package projects

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/dotdevlabs/ctlkit/pkg/clierror"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"

	"github.com/dotdevlabs/loopctl/internal/apiclient"
	"github.com/dotdevlabs/loopctl/internal/flagmeta"
	"github.com/dotdevlabs/loopctl/internal/stageagents"
)

var agentSizeIDPattern = regexp.MustCompile(`^[0-9]{1,19}$`)

func projectResource(res apiclient.SingleResult[ProjectAttrs]) apiclient.CollectionResource[ProjectAttrs] {
	return apiclient.CollectionResource[ProjectAttrs]{
		Resource:      res.Resource,
		Relationships: res.SelectRelationships("agent_size", "platform", "default_agent", "fallback_agent"),
	}
}

// projectAgents returns the ids of the default and the fallback agent ("" when none).
func projectAgents(resource interface{ DecodeRelationship(string, any) error }) (defaultAgent, fallbackAgent string, err error) {
	if defaultAgent, err = relationshipID(resource, "default_agent"); err != nil {
		return "", "", err
	}
	fallbackAgent, err = relationshipID(resource, "fallback_agent")
	return defaultAgent, fallbackAgent, err
}

func projectCols() []output.Column {
	return []output.Column{
		{Header: "ID"},
		{Header: "NAME"},
		{Header: "PLATFORM"},
		{Header: "REPO"},
		{Header: "REPO_STATE"},
		{Header: "REPO_FAILURE_REASON"},
		{Header: "DEFAULT_AGENT"},
		{Header: "FALLBACK_AGENT"},
	}
}

func projectRow(id string, attrs ProjectAttrs, resource interface{ DecodeRelationship(string, any) error }) ([]string, error) {
	platform, err := projectPlatform(resource)
	if err != nil {
		return nil, err
	}
	def, fb, err := projectAgents(resource)
	if err != nil {
		return nil, err
	}
	return []string{id, attrs.Name, platform, attrs.GitRepoURL,
		strOrEmpty(attrs.RepositoryState), strOrEmpty(attrs.RepositoryFailureReason), def, fb}, nil
}

func strOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func projectPlatform(resource interface{ DecodeRelationship(string, any) error }) (string, error) {
	var platform struct {
		Data apiclient.ResourceIdentifier `json:"data"`
	}
	err := resource.DecodeRelationship("platform", &platform)
	return platform.Data.ID, err
}

// ProjectAttrs holds the attributes nested under JSON:API data.attributes.
type ProjectAttrs struct {
	WebhookURL              *string `json:"webhook_url"`
	WebhookSecretConfigured bool    `json:"webhook_secret_configured"`
	Name                    string  `json:"name"`
	DisplayName             string  `json:"display_name"`
	GitRepoURL              string  `json:"git_repo_url"`
	RepositoryState         *string `json:"repository_state"`
	RepositoryFailureReason *string `json:"repository_failure_reason"`
	GitBranch               string  `json:"git_branch"`
	CreatedAt               string  `json:"created_at"`
}

// NewCmd returns the "projects" parent command with all verb subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "projects",
		Short: "Manage LoopControl projects",
	}
	cmd.AddCommand(listCmd())
	cmd.AddCommand(getCmd())
	cmd.AddCommand(createCmd())
	cmd.AddCommand(updateCmd())
	cmd.AddCommand(stageagents.NewProjectCmd())
	cmd.AddCommand(resolvedAgentsCmd())
	return cmd
}

// ResolvedAgentAttrs holds the attributes of a resolved agent.
type ResolvedAgentAttrs struct {
	Stage string `json:"stage"`
	Level string `json:"level"`
}

func resolvedAgentsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resolved-agents <project-id>",
		Short: "Show the agent each stage of a project resolves to, and the level that gives it (project, account or fallback)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path := "/api/projects/" + url.PathEscape(args[0]) + "/resolved_agents"
			col, err := apiclient.GetJSONAPIUnpaginatedCollection[ResolvedAgentAttrs](ctx, ctxutil.ActiveContextFrom(ctx), path, "agent", "project")
			if err != nil {
				return err
			}
			cols := []output.Column{{Header: "STAGE"}, {Header: "AGENT_ID"}, {Header: "LEVEL"}}
			rows := make([][]string, len(col.Data))
			for i, a := range col.Data {
				id, rErr := relationshipID(a, "agent")
				if rErr != nil {
					return rErr
				}
				rows[i] = []string{a.Attributes.Stage, id, a.Attributes.Level}
			}
			return ctxutil.RendererFrom(ctx).Render(cols, rows, col)
		},
	}
}

// relationshipID returns the id of a nullable to-one relationship ("" when null).
func relationshipID(resource interface{ DecodeRelationship(string, any) error }, name string) (string, error) {
	var rel struct {
		Data apiclient.ResourceIdentifier `json:"data"`
	}
	err := resource.DecodeRelationship(name, &rel)
	return rel.Data.ID, err
}

func listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all projects",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			col, err := apiclient.GetJSONAPICollectionAllPages[ProjectAttrs](ctx, activeCtx, "/api/projects", "agent_size", "platform", "default_agent", "fallback_agent")
			if err != nil {
				return err
			}

			rows := make([][]string, len(col.Data))
			for i, p := range col.Data {
				row, err := projectRow(p.ID, p.Attributes, p)
				if err != nil {
					return err
				}
				rows[i] = row
			}
			return r.Render(projectCols(), rows, col)
		},
	}
}

func getCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <id>",
		Short: "Get a project by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			path := "/api/projects/" + url.PathEscape(args[0])
			res, err := apiclient.GetJSONAPISingleFull[ProjectAttrs](ctx, activeCtx, path)
			if err != nil {
				return err
			}

			cols := append(projectCols(), output.Column{Header: "WEBHOOK_URL"}, output.Column{Header: "WEBHOOK_SECRET_CONFIGURED"})
			webhookURL := strOrEmpty(res.Attributes.WebhookURL)
			row, err := projectRow(res.ID, res.Attributes, res)
			if err != nil {
				return err
			}
			rows := [][]string{append(row, webhookURL, fmt.Sprint(res.Attributes.WebhookSecretConfigured))}
			return r.Render(cols, rows, projectResource(res))
		},
	}
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)

func validateRepo(repo string) error {
	if repo == "" {
		return clierror.New(clierror.CodeUsage, "--repo is required (org/name)", "")
	}
	_, name, _ := strings.Cut(repo, "/")
	if !repoPattern.MatchString(repo) || name == "." || name == ".." {
		return clierror.New(clierror.CodeUsage, "invalid repository", "use --repo org/name, e.g. acme/daybreak")
	}
	return nil
}

// platformLookup is used only for resolving platform names to IDs.
type platformLookup struct {
	Name string `json:"name"`
}

// pipelineLookup is used only for resolving pipeline names to IDs.
type pipelineLookup struct {
	Name string `json:"name"`
}

func repoFlagError(_ *cobra.Command, err error) error {
	if missing, ok := err.(*pflag.ValueRequiredError); ok && missing.GetFlag().Name == "repo" {
		return validateRepo("")
	}
	return err
}

const repositoryHelp = "Repository setup continues in the background after projects create returns. " +
	"Check REPO_STATE with loopctl projects get <id> (pending, created or failed). " +
	"If failed, read REPO_FAILURE_REASON and retry with loopctl projects update <id> --repo org/name."

func createCmd() *cobra.Command {
	var (
		name       string
		platformID string
		platform   string
		pipelineID string
		pipeline   string
		slug       string
		repo       string
		public     bool

		defaultAgentID int
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a project and link or create its GitHub repository",
		Long: `Specify --repo org/name. LoopControl links an existing repository or creates
a missing repository. New repositories are private unless you pass --public.
The project initially returns with repository state pending.`,
		Example: `  # Create a new private repository
  loopctl projects create --name Daybreak --platform rails --repo acme/daybreak

  # Link an existing repository
  loopctl projects create --name Storefront --platform rails --repo acme/storefront`,
		// Cobra validates arguments before context resolution and required flags.
		Args: func(_ *cobra.Command, _ []string) error { return validateRepo(repo) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()

			if err := validateRepo(repo); err != nil {
				return err
			}

			// Validate platform selector.
			if platformID == "" && platform == "" {
				return clierror.New(clierror.CodeUsage,
					"one of --platform or --platform-id is required", "")
			}
			if platformID != "" && platform != "" {
				return clierror.New(clierror.CodeUsage,
					"cannot specify both --platform and --platform-id", "")
			}

			// Validate pipeline selector (both optional, but mutually exclusive).
			if pipelineID != "" && pipeline != "" {
				return clierror.New(clierror.CodeUsage,
					"cannot specify both --pipeline and --pipeline-id", "")
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)

			// Resolve platform name to ID if needed.
			effectivePlatformID := platformID
			if platform != "" {
				col, err := apiclient.GetJSONAPICollectionAllPages[platformLookup](ctx, activeCtx, "/api/platforms")
				if err != nil {
					return err
				}
				lower := strings.ToLower(platform)
				for _, p := range col.Data {
					if strings.ToLower(p.Attributes.Name) == lower {
						effectivePlatformID = p.ID
						break
					}
				}
				if effectivePlatformID == "" {
					return clierror.New(clierror.CodeNotFound,
						fmt.Sprintf("platform %q not found", platform),
						"run 'loopctl platforms list' to see available platforms")
				}
			}

			// Resolve pipeline name to ID if needed.
			effectivePipelineID := pipelineID
			if pipeline != "" {
				col, err := apiclient.GetJSONAPICollectionAllPages[pipelineLookup](ctx, activeCtx, "/api/pipelines")
				if err != nil {
					return err
				}
				lower := strings.ToLower(pipeline)
				for _, p := range col.Data {
					if strings.ToLower(p.Attributes.Name) == lower {
						effectivePipelineID = p.ID
						break
					}
				}
				if effectivePipelineID == "" {
					return clierror.New(clierror.CodeNotFound,
						fmt.Sprintf("pipeline %q not found", pipeline),
						"run 'loopctl pipelines list' to see available pipelines")
				}
			}

			project := map[string]any{
				"display_name": name,
				"repo":         repo,
				"platform_id":  effectivePlatformID,
			}
			if slug != "" {
				project["name"] = slug
			}
			if effectivePipelineID != "" {
				project["pipeline_id"] = effectivePipelineID
			}
			if cmd.Flags().Changed("default-agent-id") {
				project["default_agent_id"] = defaultAgentID
			}
			body := map[string]any{"project": project}
			if public {
				body["new_repo_private"] = false
			}
			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				payload, err := json.Marshal(body)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would POST /api/projects %s\n", payload)
				return err
			}

			r := ctxutil.RendererFrom(ctx)
			res, err := apiclient.WriteJSONAPISingleFull[ProjectAttrs](ctx, activeCtx, http.MethodPost, "/api/projects", body)
			if err != nil {
				return err
			}

			if res.ID == "" {
				return clierror.New(clierror.CodeServerError, "project created but no ID returned", "")
			}

			row, err := projectRow(res.ID, res.Attributes, res)
			if err != nil {
				return err
			}
			return r.Render(projectCols(), [][]string{row}, projectResource(res))
		},
	}

	cmd.Flags().IntVar(&defaultAgentID, "default-agent-id", 0, "Default agent ID of the project")
	cmd.Flags().StringVar(&name, "name", "", "Human/display name for the project")
	cmd.Flags().StringVar(&platformID, "platform-id", "", "Platform ID (alternative to --platform)")
	cmd.Flags().StringVar(&platform, "platform", "", "Platform name or slug (resolved to ID; alternative to --platform-id)")
	cmd.Flags().StringVar(&pipelineID, "pipeline-id", "", "Pipeline ID (sets the project's default pipeline)")
	cmd.Flags().StringVar(&pipeline, "pipeline", "", "Pipeline name or slug (resolved to ID; alternative to --pipeline-id)")
	cmd.Flags().StringVar(&slug, "slug", "", "Project slug (the API derives it from --name when omitted)")
	cmd.Flags().StringVar(&repo, "repo", "", "Required GitHub repository in org/name form. "+repositoryHelp)
	cmd.Flags().BoolVar(&public, "public", false, "Make a new repository public (default private)")
	cmd.SetFlagErrorFunc(repoFlagError)
	_ = cmd.MarkFlagRequired("repo")

	_ = cmd.MarkFlagRequired("name")

	return cmd
}

func updateCmd() *cobra.Command {
	var webhookURL, webhookSecret, agentSizeID, repo string
	var secretStdin, disableWebhook bool
	var (
		displayName     string
		gitBranch       string
		environmentID   int
		containerImage  string
		platformID      int
		pipelineID      int
		failurePolicy   string
		fallbackAgentID int
		defaultAgentID  int
		clearDefault    bool
	)

	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Update a project",
		Long: `Update only the fields you specify. Use --repo only when repository setup
failed. Supply the same repository or a corrected name. The retry returns
pending and keeps the original visibility and bootstrap options.`,
		Example: `  loopctl projects update 1 --repo acme/daybreak`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if cmd.Flags().Changed("repo") {
				return validateRepo(repo)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if clearDefault && cmd.Flags().Changed("default-agent-id") {
				return clierror.New(clierror.CodeUsage, "cannot combine --default-agent-id and --clear-default-agent", "")
			}
			directSecret := cmd.Flags().Changed("webhook-signing-secret")
			if directSecret && secretStdin {
				return clierror.New(clierror.CodeUsage, "cannot combine --webhook-signing-secret and --webhook-signing-secret-stdin", "")
			}
			if disableWebhook && (cmd.Flags().Changed("webhook-url") || directSecret || secretStdin) {
				return clierror.New(clierror.CodeUsage, "cannot combine --disable-webhook with webhook configuration flags", "")
			}
			if secretStdin {
				input, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return clierror.New(clierror.CodeUsage, "could not read webhook signing secret from standard input", "")
				}
				webhookSecret = string(input)
				if strings.HasSuffix(webhookSecret, "\n") {
					webhookSecret = strings.TrimSuffix(strings.TrimSuffix(webhookSecret, "\n"), "\r")
				}
			}
			ctx = apiclient.WithSensitiveValue(ctx, webhookSecret)

			patch := map[string]any{}
			if cmd.Flags().Changed("repo") {
				if err := validateRepo(repo); err != nil {
					return err
				}
				patch["repo"] = repo
			}
			if cmd.Flags().Changed("agent-size-id") {
				switch {
				case agentSizeID == "":
					patch["agent_size_id"] = nil
				case agentSizeIDPattern.MatchString(agentSizeID):
					patch["agent_size_id"] = agentSizeID
				default:
					return clierror.New(clierror.CodeUsage, "agent size ID must contain 1 to 19 digits", "")
				}
			}
			if cmd.Flags().Changed("webhook-url") {
				patch["webhook_url"] = webhookURL
			}
			if directSecret || secretStdin {
				patch["webhook_signing_secret"] = webhookSecret
			}
			if disableWebhook {
				patch["disable_webhook"] = true
			}
			if cmd.Flags().Changed("display-name") {
				patch["display_name"] = displayName
			}
			if cmd.Flags().Changed("git-branch") {
				patch["git_branch"] = gitBranch
			}
			if cmd.Flags().Changed("environment-id") {
				patch["environment_id"] = environmentID
			}
			if cmd.Flags().Changed("container-image") {
				patch["container_image"] = containerImage
			}
			if cmd.Flags().Changed("platform-id") {
				patch["platform_id"] = platformID
			}
			if cmd.Flags().Changed("pipeline-id") {
				patch["pipeline_id"] = pipelineID
			}
			if cmd.Flags().Changed("failure-policy") {
				patch["failure_policy"] = failurePolicy
			}
			if cmd.Flags().Changed("fallback-agent-id") {
				patch["fallback_agent_id"] = fallbackAgentID
			}
			if clearDefault {
				patch["default_agent_id"] = nil
			} else if cmd.Flags().Changed("default-agent-id") {
				patch["default_agent_id"] = defaultAgentID
			}

			if len(patch) == 0 {
				return clierror.New(clierror.CodeUsage, "no fields to update",
					"provide at least one flag such as --repo, --pipeline-id or --display-name")
			}

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				preview := make(map[string]any, len(patch))
				for field, value := range patch {
					if field == "webhook_signing_secret" {
						value = "[REDACTED]"
					}
					preview[field] = value
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would PATCH /api/projects/%s %v\n", args[0], preview)
				return nil
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			body := map[string]any{"project": patch}
			path := "/api/projects/" + url.PathEscape(args[0])

			res, err := apiclient.WriteJSONAPISingleFull[ProjectAttrs](ctx, activeCtx, http.MethodPatch, path, body)
			if err != nil {
				return err
			}

			row, err := projectRow(res.ID, res.Attributes, res)
			if err != nil {
				return err
			}
			return r.Render(projectCols(), [][]string{row}, projectResource(res))
		},
	}

	cmd.SetFlagErrorFunc(repoFlagError)
	cmd.Flags().StringVar(&repo, "repo", "", "Retry with the same or corrected org/name. "+repositoryHelp)
	cmd.Flags().StringVar(&displayName, "display-name", "", "Human display name for the project")
	cmd.Flags().StringVar(&webhookURL, "webhook-url", "", "Stage-change webhook destination URL")
	cmd.Flags().StringVar(&webhookSecret, "webhook-signing-secret", "", "Webhook signing secret (never printed; prefer --webhook-signing-secret-stdin)")
	cmd.Flags().BoolVar(&secretStdin, "webhook-signing-secret-stdin", false, "Read webhook signing secret from standard input; remove one trailing LF or CRLF, preserving other whitespace")
	cmd.Flags().BoolVar(&disableWebhook, "disable-webhook", false, "Disable the stage-change webhook")
	cmd.Flags().StringVar(&gitBranch, "git-branch", "", "Default git branch")
	cmd.Flags().IntVar(&environmentID, "environment-id", 0, "Environment ID")
	cmd.Flags().StringVar(&containerImage, "container-image", "", "Container image")
	cmd.Flags().IntVar(&platformID, "platform-id", 0, "Platform ID")
	cmd.Flags().IntVar(&pipelineID, "pipeline-id", 0, "Pipeline ID (sets the project's default pipeline)")
	cmd.Flags().StringVar(&agentSizeID, "agent-size-id", "", "Agent size catalog ID; pass an empty value to clear the assignment")
	flagmeta.SchemaFromSpec(cmd, "agent-size-id", "#/components/schemas/ProjectAgentSizeUpdateId", false)
	cmd.Flags().StringVar(&failurePolicy, "failure-policy", "", "Failure policy")
	cmd.Flags().IntVar(&fallbackAgentID, "fallback-agent-id", 0, "Fallback agent ID")
	cmd.Flags().IntVar(&defaultAgentID, "default-agent-id", 0, "Default agent ID of the project")
	cmd.Flags().BoolVar(&clearDefault, "clear-default-agent", false, "Clear the default agent of the project")

	return cmd
}
