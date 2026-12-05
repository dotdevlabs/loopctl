// Package stageagents implements the stage agent commands of loopctl: the
// agent that runs each stage for the account or for one project.
package stageagents

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dotdevlabs/ctlkit/pkg/clierror"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"

	"github.com/dotdevlabs/loopctl/internal/apiclient"
)

// Stages lists the stage names of the contract, in stage order.
var Stages = []string{"proposed", "planning", "implementing", "documenting", "verifying", "reviewing"}

// Attrs holds the attributes of a stage agent assignment.
type Attrs struct {
	Stage     string `json:"stage"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ValidateStage returns a usage error when stage is not a contract stage.
func ValidateStage(stage string) error {
	for _, s := range Stages {
		if s == stage {
			return nil
		}
	}
	return clierror.New(clierror.CodeUsage,
		fmt.Sprintf("unknown stage %q", stage),
		"use one of: "+strings.Join(Stages, ", "))
}

// ParseAgentID parses an agent id argument.
func ParseAgentID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, clierror.New(clierror.CodeUsage, "agent id must be an integer",
			"pass the numeric id of an agent, as shown by `loopctl agents list`")
	}
	return id, nil
}

// NewCmd returns the "stage-agents" command for the stage agents of the account.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stage-agents",
		Short: "Manage the agents that run each stage for the account",
	}
	cmd.AddCommand(ListCmd("/api/stage_agent_assignments", false))
	cmd.AddCommand(SetCmd("/api/stage_agent_assignments", false))
	cmd.AddCommand(ClearCmd("/api/stage_agent_assignments", false))
	return cmd
}

// NewProjectCmd returns the "stage-agents" command that goes under "projects".
func NewProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stage-agents",
		Short: "Manage the agents that run each stage for a project",
	}
	cmd.AddCommand(ListCmd("/api/projects/%s/stage_agent_assignments", true))
	cmd.AddCommand(SetCmd("/api/projects/%s/stage_agent_assignments", true))
	cmd.AddCommand(ClearCmd("/api/projects/%s/stage_agent_assignments", true))
	return cmd
}

// basePath builds the collection path; with a project the template holds %s.
func basePath(tmpl string, project bool, args []string) (string, []string) {
	if !project {
		return tmpl, args
	}
	return fmt.Sprintf(tmpl, url.PathEscape(args[0])), args[1:]
}

func argCount(project bool, n int) int {
	if project {
		return n + 1
	}
	return n
}

func agentID(rel func(string, any) error) (string, error) {
	var agent struct {
		Data apiclient.ResourceIdentifier `json:"data"`
	}
	if err := rel("agent", &agent); err != nil {
		return "", err
	}
	return agent.Data.ID, nil
}

func cols() []output.Column {
	return []output.Column{{Header: "STAGE"}, {Header: "AGENT_ID"}, {Header: "UPDATED_AT"}}
}

// ListCmd lists the stage agents under the collection path.
func ListCmd(pathTmpl string, project bool) *cobra.Command {
	use := "list"
	if project {
		use = "list <project-id>"
	}
	return &cobra.Command{
		Use:   use,
		Short: "List the stage agents, in the order of the stages",
		Args:  cobra.ExactArgs(argCount(project, 0)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path, _ := basePath(pathTmpl, project, args)
			col, err := apiclient.GetJSONAPIUnpaginatedCollection[Attrs](ctx, ctxutil.ActiveContextFrom(ctx), path, "agent", "project", "account")
			if err != nil {
				return err
			}
			rows := make([][]string, len(col.Data))
			for i, a := range col.Data {
				id, rErr := agentID(a.DecodeRelationship)
				if rErr != nil {
					return rErr
				}
				rows[i] = []string{a.Attributes.Stage, id, a.Attributes.UpdatedAt}
			}
			return ctxutil.RendererFrom(ctx).Render(cols(), rows, col)
		},
	}
}

// SetCmd sets the agent of one stage.
func SetCmd(pathTmpl string, project bool) *cobra.Command {
	use := "set <stage> <agent-id>"
	if project {
		use = "set <project-id> <stage> <agent-id>"
	}
	return &cobra.Command{
		Use:   use,
		Short: "Set the agent that runs one stage (stages: " + strings.Join(Stages, ", ") + ")",
		Args:  cobra.ExactArgs(argCount(project, 2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path, rest := basePath(pathTmpl, project, args)
			if err := ValidateStage(rest[0]); err != nil {
				return err
			}
			id, err := ParseAgentID(rest[1])
			if err != nil {
				return err
			}
			path += "/" + url.PathEscape(rest[0])
			body := map[string]any{"stage_agent_assignment": map[string]any{"agent_id": id}}

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				b, mErr := json.Marshal(body)
				if mErr != nil {
					return mErr
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would PATCH %s %s\n", path, b)
				return nil
			}

			res, err := apiclient.WriteJSONAPISingleFull[Attrs](ctx, ctxutil.ActiveContextFrom(ctx), "PATCH", path, body)
			if err != nil {
				return err
			}
			aid, err := agentID(res.DecodeRelationship)
			if err != nil {
				return err
			}
			rows := [][]string{{res.Attributes.Stage, aid, res.Attributes.UpdatedAt}}
			out := apiclient.CollectionResource[Attrs]{
				Resource:      res.Resource,
				Relationships: res.SelectRelationships("agent", "project", "account"),
			}
			return ctxutil.RendererFrom(ctx).Render(cols(), rows, out)
		},
	}
}

// ClearCmd clears the agent of one stage.
func ClearCmd(pathTmpl string, project bool) *cobra.Command {
	use := "clear <stage>"
	if project {
		use = "clear <project-id> <stage>"
	}
	return &cobra.Command{
		Use:   use,
		Short: "Clear the agent of one stage (stages: " + strings.Join(Stages, ", ") + ")",
		Args:  cobra.ExactArgs(argCount(project, 1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path, rest := basePath(pathTmpl, project, args)
			if err := ValidateStage(rest[0]); err != nil {
				return err
			}
			path += "/" + url.PathEscape(rest[0])
			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would DELETE %s\n", path)
				return nil
			}
			return apiclient.DeleteJSONAPI(ctx, ctxutil.ActiveContextFrom(ctx), path)
		},
	}
}
