// Package projects implements the "projects" resource commands for loopctl.
package projects

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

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
	return []string{id, attrs.Name, platform, attrs.GitRepoURL, def, fb}, nil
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
			webhookURL := ""
			if res.Attributes.WebhookURL != nil {
				webhookURL = *res.Attributes.WebhookURL
			}
			row, err := projectRow(res.ID, res.Attributes, res)
			if err != nil {
				return err
			}
			rows := [][]string{append(row, webhookURL, fmt.Sprint(res.Attributes.WebhookSecretConfigured))}
			return r.Render(cols, rows, projectResource(res))
		},
	}
}

// slugFromName derives a slug from a human display name.
// Spaces and underscores become hyphens; non-alphanumeric chars are stripped;
// leading digits/hyphens are removed; consecutive hyphens are collapsed.
func slugFromName(name string) (string, error) {
	s := strings.ToLower(name)
	s = strings.NewReplacer(" ", "-", "_", "-").Replace(s)

	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	s = b.String()

	s = strings.TrimLeft(s, "0123456789-")
	s = strings.TrimRight(s, "-")

	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}

	if s == "" {
		return "", clierror.New(clierror.CodeUsage,
			"cannot derive a valid slug from the given name",
			"use --slug to provide one explicitly (lowercase letters/digits/hyphens, must start with a letter)")
	}
	return s, nil
}

// platformLookup is used only for resolving platform names to IDs.
type platformLookup struct {
	Name string `json:"name"`
}

// pipelineLookup is used only for resolving pipeline names to IDs.
type pipelineLookup struct {
	Name string `json:"name"`
}

func createCmd() *cobra.Command {
	var (
		name       string
		platformID string
		platform   string
		pipelineID string
		pipeline   string
		slug       string
		repo       string

		defaultAgentID int
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new project",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()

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

			// Determine effective slug for new-repo path.
			effectiveSlug := slug
			if effectiveSlug == "" && repo == "" {
				derived, err := slugFromName(name)
				if err != nil {
					return err
				}
				effectiveSlug = derived
			}

			withDefaultAgent := cmd.Flags().Changed("default-agent-id")
			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				if withDefaultAgent {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: default_agent_id=%d\n", defaultAgentID)
				}
				if repo != "" {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(),
						"dry-run: would POST /api/projects {display_name=%q platform_id=%q git_repo_url=%q}\n",
						name, effectivePlatformID, repo)
				} else {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(),
						"dry-run: would POST /api/projects {display_name=%q name=%q platform_id=%q pipeline_id=%q}\n",
						name, effectiveSlug, effectivePlatformID, effectivePipelineID)
				}
				return nil
			}

			r := ctxutil.RendererFrom(ctx)

			var body map[string]any
			if repo != "" {
				// Existing-repo path.
				body = map[string]any{
					"project": map[string]any{
						"display_name": name,
						"platform_id":  effectivePlatformID,
						"git_repo_url": repo,
					},
				}
			} else {
				// New-project path: slug goes into project.name.
				proj := map[string]any{
					"display_name": name,
					"name":         effectiveSlug,
					"platform_id":  effectivePlatformID,
				}
				if effectivePipelineID != "" {
					proj["pipeline_id"] = effectivePipelineID
				}
				body = map[string]any{
					"project": proj,
				}
			}

			if withDefaultAgent {
				if proj, ok := body["project"].(map[string]any); ok {
					proj["default_agent_id"] = defaultAgentID
				}
			}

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
	cmd.Flags().StringVar(&slug, "slug", "", "Override derived slug (lowercase letters/digits/hyphens, must start with a letter)")
	cmd.Flags().StringVar(&repo, "repo", "", "Existing repository URL; triggers existing-repo path instead of new project")

	_ = cmd.MarkFlagRequired("name")

	return cmd
}

func updateCmd() *cobra.Command {
	var webhookURL, webhookSecret, agentSizeID string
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
		Args:  cobra.ExactArgs(1),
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
					"provide at least one flag such as --pipeline-id or --display-name")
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
