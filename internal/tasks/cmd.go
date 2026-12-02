// Package tasks implements the "tasks" resource commands for loopctl.
package tasks

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/spf13/cobra"

	"github.com/dotdevlabs/ctlkit/pkg/clierror"
	"github.com/dotdevlabs/ctlkit/pkg/config"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"

	"github.com/dotdevlabs/loopctl/internal/apiclient"
)

// ComputeCost holds the cost breakdown returned by the LoopControl API.
type ComputeCost struct {
	AmountCents int    `json:"amount_cents"`
	Currency    string `json:"currency"`
	Final       bool   `json:"final"`
}

// TaskAttrs holds the attributes nested under JSON:API data.attributes.
type TaskAttrs struct {
	StageVersion                int          `json:"stage_version"`
	Terminal                    bool         `json:"terminal"`
	AwaitingHumanGate           bool         `json:"awaiting_human_gate"`
	AwaitingHumanGateStage      *string      `json:"awaiting_human_gate_stage"`
	ProjectID                   string       `json:"project_id"`
	Kind                        string       `json:"kind"`
	Title                       string       `json:"title"`
	Description                 string       `json:"description"`
	Status                      string       `json:"status"`
	Stage                       string       `json:"stage"`
	CurrentState                string       `json:"current_state"`
	PRNumber                    int          `json:"pr_number"`
	PRURL                       string       `json:"pr_url"`
	PRMergedAt                  string       `json:"pr_merged_at"`
	MergeCommitSHA              string       `json:"merge_commit_sha"`
	CIStatus                    string       `json:"ci_status"`
	CIStatusURL                 string       `json:"ci_status_url"`
	CIFailedCheck               *string      `json:"ci_failed_check"`
	BlockedReason               string       `json:"blocked_reason"`
	CompletedAt                 string       `json:"completed_at"`
	PickedUpAt                  string       `json:"picked_up_at"`
	PromptHash                  string       `json:"prompt_hash"`
	DependsOn                   []string     `json:"depends_on"`
	DependenciesMet             bool         `json:"dependencies_met"`
	BlockingDependencyIDs       []string     `json:"blocking_dependency_ids"`
	CreatedAt                   string       `json:"created_at"`
	UpdatedAt                   string       `json:"updated_at"`
	BillableComputeMinutes      int          `json:"billable_compute_minutes"`
	BillableComputeMinutesFinal bool         `json:"billable_compute_minutes_final"`
	ComputeCost                 *ComputeCost `json:"compute_cost,omitempty"`
}

// ActivityAttrs holds the attributes nested under JSON:API data.attributes for task activities.
type ActivityAttrs struct {
	Action      string `json:"action"`
	Details     string `json:"details"`
	ContainerID string `json:"container_id"`
	CreatedAt   string `json:"created_at"`
}

type taskActionAttrs struct {
	Status *string `json:"status"`
	Stage  *string `json:"stage"`
}

func (a taskActionAttrs) output(id string) map[string]string {
	return map[string]string{"id": id, "status": *a.Status, "stage": *a.Stage}
}

// NewCmd returns the "tasks" parent command with all verb subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "Manage LoopControl tasks",
	}
	cmd.AddCommand(listCmd())
	cmd.AddCommand(getCmd())
	cmd.AddCommand(createCmd())
	cmd.AddCommand(updateCmd())
	cmd.AddCommand(watchCmd())
	cmd.AddCommand(cancelCmd())
	cmd.AddCommand(unblockCmd())
	cmd.AddCommand(approveCmd())
	cmd.AddCommand(commentsCmd())
	cmd.AddCommand(todosCmd())
	cmd.AddCommand(recordingsCmd())
	cmd.AddCommand(containersCmd())
	cmd.AddCommand(transitionsCmd())
	return cmd
}

func listCmd() *cobra.Command {
	var projectID string

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List tasks for a project, including stage_version",
		Long:  "List tasks for a project. Output includes stage_version (integer, the task stage-change version carried by webhook messages), billable_compute_minutes (integer, cumulative billable compute minutes), billable_compute_minutes_final (boolean, true when the task is terminal and billing is closed), and compute_cost (object with amount_cents, currency, and final fields).",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			path := "/api/tasks"
			if projectID != "" {
				path += "?project_id=" + url.QueryEscape(projectID)
			}
			col, err := apiclient.GetJSONAPICollectionAllPages[TaskAttrs](ctx, activeCtx, path)
			if err != nil {
				return err
			}

			cols := []output.Column{
				{Header: "ID"},
				{Header: "KIND"},
				{Header: "TITLE"},
				{Header: "STAGE"},
				{Header: "STAGE_VERSION"},
				{Header: "STATUS"},
				{Header: "BLOCKED_REASON"},
				{Header: "BILLABLE_MINS"},
				{Header: "MINS_FINAL"},
				{Header: "COMPUTE_COST"},
				{Header: "COST_FINAL"},
			}
			rows := make([][]string, len(col.Data))
			for i, t := range col.Data {
				rows[i] = []string{
					t.ID,
					t.Attributes.Kind,
					t.Attributes.Title,
					t.Attributes.Stage,
					fmt.Sprint(t.Attributes.StageVersion),
					t.Attributes.Status,
					t.Attributes.BlockedReason,
					fmt.Sprintf("%d", t.Attributes.BillableComputeMinutes),
					fmt.Sprintf("%v", t.Attributes.BillableComputeMinutesFinal),
					computeCostStr(t.Attributes.ComputeCost),
					computeCostFinalStr(t.Attributes.ComputeCost),
				}
			}
			return r.Render(cols, rows, col)
		},
	}

	cmd.Flags().StringVar(&projectID, "project-id", "", "Project ID to filter tasks (optional; omit for account-wide listing)")
	return cmd
}

// ciFailedCheckStr renders the failing check run name, blank when null.
func ciFailedCheckStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func getCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <id>",
		Short: "Get a task by ID, including stage_version",
		Long:  "Get a task by ID. Output includes stage_version (integer, the task stage-change version carried by webhook messages), billable_compute_minutes (integer, cumulative billable compute minutes), billable_compute_minutes_final (boolean, true when the task is terminal and billing is closed), and compute_cost (object with amount_cents, currency, and final fields). ci_failed_check (string or null) is the name of the failing check run while ci_status is failure; the CI_FAILED_CHECK column is blank when it is null.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			path := "/api/tasks/" + url.PathEscape(args[0])
			res, err := apiclient.GetJSONAPISingle[TaskAttrs](ctx, activeCtx, path)
			if err != nil {
				return err
			}

			t := res.Attributes
			cols := []output.Column{
				{Header: "ID"},
				{Header: "KIND"},
				{Header: "TITLE"},
				{Header: "STAGE"},
				{Header: "STAGE_VERSION"},
				{Header: "STATUS"},
				{Header: "BLOCKED_REASON"},
				{Header: "CI_FAILED_CHECK"},
				{Header: "DEPENDENCIES_MET"},
				{Header: "BILLABLE_MINS"},
				{Header: "MINS_FINAL"},
				{Header: "COMPUTE_COST"},
				{Header: "COST_FINAL"},
			}
			rows := [][]string{{
				res.ID,
				t.Kind,
				t.Title,
				t.Stage,
				fmt.Sprint(t.StageVersion),
				t.Status,
				t.BlockedReason,
				ciFailedCheckStr(t.CIFailedCheck),
				fmt.Sprintf("%v", t.DependenciesMet),
				fmt.Sprintf("%d", t.BillableComputeMinutes),
				fmt.Sprintf("%v", t.BillableComputeMinutesFinal),
				computeCostStr(t.ComputeCost),
				computeCostFinalStr(t.ComputeCost),
			}}
			return r.Render(cols, rows, res)
		},
	}
}

func createCmd() *cobra.Command {
	var (
		projectID   string
		kind        string
		title       string
		description string
		dependsOn   []string
		watch       bool
		intervalStr string
		timeoutStr  string
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new task",
		Long:  "Create a new task. With --watch, follow server task state through human approval and later stages until terminal, blocked, or timeout. With --json --watch, progress goes to stderr and the final JSON document goes to stdout.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(),
					"dry-run: would POST /api/tasks {project_id=%q kind=%q title=%q depends_on=%v}\n",
					projectID, kind, title, dependsOn)
				return nil
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			taskBody := map[string]any{
				"project_id":  projectID,
				"kind":        kind,
				"title":       title,
				"description": description,
			}
			if len(dependsOn) > 0 {
				taskBody["depends_on"] = dependsOn
			}
			body := map[string]any{
				"task": taskBody,
			}
			res, err := apiclient.PostJSONBodyJSONAPIResponse[TaskAttrs](ctx, activeCtx, "/api/tasks", body)
			if err != nil {
				return err
			}

			t := res.Attributes
			cols := []output.Column{
				{Header: "ID"},
				{Header: "KIND"},
				{Header: "TITLE"},
				{Header: "STAGE"},
				{Header: "STATUS"},
			}
			rows := [][]string{{res.ID, t.Kind, t.Title, t.Stage, t.Status}}
			if !watch || !ctxutil.GlobalFlagsFrom(ctx).JSON {
				if err := r.Render(cols, rows, res); err != nil {
					return err
				}
			}

			if watch {
				return watchTask(
					ctx,
					activeCtx,
					cmd.OutOrStdout(),
					cmd.ErrOrStderr(),
					ctxutil.GlobalFlagsFrom(ctx).JSON,
					res.ID,
					intervalStr,
					timeoutStr,
				)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&projectID, "project-id", "", "Project ID")
	cmd.Flags().StringVar(&kind, "kind", "", "Task kind")
	cmd.Flags().StringVar(&title, "title", "", "Task title")
	cmd.Flags().StringVar(&description, "description", "", "Task description")
	cmd.Flags().StringArrayVar(&dependsOn, "depends-on", nil, "Task ID this task depends on; repeat to add multiple")
	cmd.Flags().BoolVar(&watch, "watch", false, "Follow the task to a terminal state after creating it")
	cmd.Flags().StringVar(&intervalStr, "interval", "15s", "Poll interval when --watch is set (e.g. 15s, 1m)")
	cmd.Flags().StringVar(&timeoutStr, "timeout", "", "Give up after this duration when --watch is set (e.g. 30m); empty means no timeout")

	_ = cmd.MarkFlagRequired("project-id")
	_ = cmd.MarkFlagRequired("kind")
	_ = cmd.MarkFlagRequired("title")
	_ = cmd.MarkFlagRequired("description")

	return cmd
}

func updateCmd() *cobra.Command {
	var (
		implementationCriteria string
		verificationCriteria   string
		dependsOn              []string
		removeDependsOn        []string
		clearDependsOn         bool
	)

	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Update a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			dependsOnChanged := cmd.Flags().Changed("depends-on")
			removeChanged := cmd.Flags().Changed("remove-depends-on")
			clearChanged := cmd.Flags().Changed("clear-depends-on")

			if dependsOnChanged && (removeChanged || clearChanged) {
				return clierror.New(clierror.CodeUsage, "--depends-on cannot be combined with --remove-depends-on or --clear-depends-on", "")
			}
			if removeChanged && clearChanged {
				return clierror.New(clierror.CodeUsage, "--remove-depends-on cannot be combined with --clear-depends-on", "")
			}

			patch := map[string]any{}
			if cmd.Flags().Changed("implementation-criteria") {
				patch["implementation_criteria"] = implementationCriteria
			}
			if cmd.Flags().Changed("verification-criteria") {
				patch["verification_criteria"] = verificationCriteria
			}
			if dependsOnChanged {
				patch["depends_on"] = dependsOn
			}
			if clearChanged {
				patch["depends_on"] = []string{}
			}

			if len(patch) == 0 && !removeChanged {
				return clierror.New(clierror.CodeUsage, "no fields to update", "provide at least one of --implementation-criteria, --verification-criteria, --depends-on, --remove-depends-on, --clear-depends-on")
			}

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				if removeChanged {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would PATCH /api/tasks/%s (remove from depends_on: %v, other: %v)\n", args[0], removeDependsOn, patch)
				} else {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "dry-run: would PATCH /api/tasks/%s %v\n", args[0], patch)
				}
				return nil
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)
			r := ctxutil.RendererFrom(ctx)

			if removeChanged {
				path := "/api/tasks/" + url.PathEscape(args[0])
				current, err := apiclient.GetJSONAPISingle[TaskAttrs](ctx, activeCtx, path)
				if err != nil {
					return err
				}
				removeSet := make(map[string]struct{}, len(removeDependsOn))
				for _, id := range removeDependsOn {
					removeSet[id] = struct{}{}
				}
				remaining := make([]string, 0, len(current.Attributes.DependsOn))
				for _, id := range current.Attributes.DependsOn {
					if _, skip := removeSet[id]; !skip {
						remaining = append(remaining, id)
					}
				}
				patch["depends_on"] = remaining
			}

			body := map[string]any{"task": patch}
			path := "/api/tasks/" + url.PathEscape(args[0])

			res, err := apiclient.PatchJSONBodyJSONAPIResponse[TaskAttrs](ctx, activeCtx, path, body)
			if err != nil {
				return err
			}

			t := res.Attributes
			cols := []output.Column{
				{Header: "ID"},
				{Header: "KIND"},
				{Header: "TITLE"},
				{Header: "STAGE"},
				{Header: "STATUS"},
			}
			rows := [][]string{{res.ID, t.Kind, t.Title, t.Stage, t.Status}}
			return r.Render(cols, rows, res)
		},
	}

	cmd.Flags().StringVar(&implementationCriteria, "implementation-criteria", "", "Implementation plan written by the planning agent")
	cmd.Flags().StringVar(&verificationCriteria, "verification-criteria", "", "Verification steps for the implementing agent")
	cmd.Flags().StringArrayVar(&dependsOn, "depends-on", nil, "Complete list of dependency task IDs (repeatable); replaces existing list")
	cmd.Flags().StringArrayVar(&removeDependsOn, "remove-depends-on", nil, "Task ID to remove from dependencies (repeatable); reads current list then sends remainder")
	cmd.Flags().BoolVar(&clearDependsOn, "clear-depends-on", false, "Remove all dependencies")

	return cmd
}

func cancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <id>",
		Short: "Cancel a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(),
					"dry-run: would POST /api/tasks/%s/cancellation\n", args[0])
				return nil
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)
			out := cmd.OutOrStdout()

			path := "/api/tasks/" + url.PathEscape(args[0]) + "/cancellation"
			res, err := apiclient.PostJSONAPIAction[taskActionAttrs](ctx, activeCtx, path)
			if err != nil {
				return err
			}
			if res.Attributes.Status == nil || res.Attributes.Stage == nil {
				return fmt.Errorf("cancellation response contract error: status and stage must be strings in data.attributes")
			}
			status, stage := *res.Attributes.Status, *res.Attributes.Stage

			if ctxutil.GlobalFlagsFrom(ctx).JSON {
				return output.JSONTo(out, res.Attributes.output(args[0]))
			}
			_, _ = fmt.Fprintf(out, "task %s: status %s, stage %s\n", args[0], status, stage)
			return nil
		},
	}
}

func unblockCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unblock <id>",
		Short: "Unblock a blocked task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			if ctxutil.GlobalFlagsFrom(ctx).DryRun {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(),
					"dry-run: would POST /api/tasks/%s/unblock\n", args[0])
				return nil
			}

			activeCtx := ctxutil.ActiveContextFrom(ctx)
			out := cmd.OutOrStdout()

			path := "/api/tasks/" + url.PathEscape(args[0]) + "/unblock"
			res, err := apiclient.PostJSONAPIAction[taskActionAttrs](ctx, activeCtx, path)
			if err != nil {
				return err
			}
			if res.Attributes.Status == nil || res.Attributes.Stage == nil {
				return fmt.Errorf("unblock response contract error: status and stage must be strings in data.attributes")
			}

			if ctxutil.GlobalFlagsFrom(ctx).JSON {
				return output.JSONTo(out, res.Attributes.output(args[0]))
			}
			_, _ = fmt.Fprintf(out, "task %s unblocked\n", args[0])
			return nil
		},
	}
}

func approveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "approve <id>",
		Short: "Approve the current human gate of a task",
		Long:  "Approve the current human gate of a task. Requires a user-owned API token.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			flags := ctxutil.GlobalFlagsFrom(ctx)
			out := cmd.OutOrStdout()
			path := "/api/tasks/" + url.PathEscape(args[0]) + "/gate_approval"
			if flags.DryRun {
				_, _ = fmt.Fprintf(out, "dry-run: would POST %s\n", path)
				return nil
			}

			res, err := apiclient.PostJSONAPIAction[TaskAttrs](ctx, ctxutil.ActiveContextFrom(ctx), path)
			if err != nil {
				return err
			}
			if flags.JSON {
				return output.JSONTo(out, res)
			}
			_, _ = fmt.Fprintf(out, "task %s approved\n", args[0])
			return nil
		},
	}
}

func computeCostStr(c *ComputeCost) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%d %s", c.AmountCents, c.Currency)
}

func computeCostFinalStr(c *ComputeCost) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%v", c.Final)
}

func watchTask(
	ctx context.Context,
	activeCtx *config.Context,
	out io.Writer,
	errOut io.Writer,
	jsonMode bool,
	taskID string,
	intervalStr string,
	timeoutStr string,
) error {
	iv, err := time.ParseDuration(intervalStr)
	if err != nil || iv <= 0 {
		return clierror.New(clierror.CodeUsage, "invalid --interval: must be a positive duration", "")
	}

	var timeoutDur time.Duration
	if timeoutStr != "" {
		timeoutDur, err = time.ParseDuration(timeoutStr)
		if err != nil || timeoutDur <= 0 {
			return clierror.New(clierror.CodeUsage, "invalid --timeout: must be a positive duration", "")
		}
	}

	parentCtx := ctx
	if timeoutStr != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeoutDur)
		defer cancel()
	}

	taskPath := "/api/tasks/" + url.PathEscape(taskID)
	activitiesPath := taskPath + "/activities"

	var lastStage string
	var lastPRNumber int
	var lastActID string
	firstPoll := true
	var waiting bool
	var waitingStage string

	poll := func() (bool, error) {
		res, err := apiclient.GetJSONAPISingleFull[TaskAttrs](ctx, activeCtx, taskPath)
		if err != nil {
			return false, err
		}
		if sp := apiclient.SelfLinkPath(res.Self(), activeCtx.BaseURL); sp != "" {
			taskPath = sp
			activitiesPath = sp + "/activities"
		}
		t := res.Attributes

		actsColl, err := apiclient.GetJSONAPICollectionAllPages[ActivityAttrs](ctx, activeCtx, activitiesPath)
		if err != nil {
			return false, err
		}

		var newestID string
		var newestAction string
		var newestDetails string
		if len(actsColl.Data) > 0 {
			newest := actsColl.Data[len(actsColl.Data)-1]
			newestID = newest.ID
			newestAction = newest.Attributes.Action
			newestDetails = newest.Attributes.Details
		}

		stageChanged := t.Stage != lastStage
		prChanged := t.PRNumber != lastPRNumber
		// Activity that exists when the watch starts is already seen, not new.
		actChanged := !firstPoll && newestID != "" && newestID != lastActID
		if firstPoll {
			lastActID = newestID
			stageChanged = true
			firstPoll = false
		}

		if stageChanged || prChanged || actChanged {
			lastStage = t.Stage
			lastPRNumber = t.PRNumber
			if newestID != "" {
				lastActID = newestID
			}

			if !jsonMode {
				ts := time.Now().UTC().Format(time.RFC3339)
				if actChanged && newestAction != "" {
					_, _ = fmt.Fprintf(out, "%s stage=%s pr=%d %s\n", ts, t.Stage, t.PRNumber, newestAction)
				} else {
					_, _ = fmt.Fprintf(out, "%s stage=%s pr=%d\n", ts, t.Stage, t.PRNumber)
				}
			}
		}

		// A container error is recoverable (LoopControl retries the container),
		// so it is reported but never ends the watch.
		if actChanged && newestAction == "container.error" && !jsonMode {
			_, _ = fmt.Fprintf(out, "container error: %s\n", newestDetails)
		}

		gateStage := t.Stage
		if t.AwaitingHumanGateStage != nil {
			gateStage = *t.AwaitingHumanGateStage
		}
		if t.AwaitingHumanGate && (!waiting || gateStage != waitingStage) {
			progress := out
			if jsonMode {
				progress = errOut
			}
			_, _ = fmt.Fprintf(progress, "task waiting for approval at stage %s", gateStage)
			if t.PRURL != "" {
				_, _ = fmt.Fprintf(progress, " (%s)", t.PRURL)
			}
			_, _ = fmt.Fprintf(progress, ". Run: loopctl tasks approve %s\n", taskID)
		}
		waiting, waitingStage = t.AwaitingHumanGate, gateStage

		if t.Status == "blocked" {
			msg := "task blocked"
			if t.BlockedReason != "" {
				msg += ": " + t.BlockedReason
			}
			if jsonMode {
				_ = output.JSONTo(out, res)
			} else {
				_, _ = fmt.Fprintf(out, "blocked reason: %s\n", t.BlockedReason)
			}
			return true, clierror.New(clierror.CodeServerError, msg, "")
		}
		if t.Terminal {
			if jsonMode {
				_ = output.JSONTo(out, res)
			}
			switch t.Status {
			case "completed":
				return true, nil
			case "rejected":
				return true, clierror.New(clierror.CodeServerError, "task rejected", "")
			default:
				return true, clierror.New(clierror.CodeServerError, "unexpected terminal task status: "+t.Status, "")
			}
		}

		return false, nil
	}

	failureDelay := time.Duration(0)
	timeoutError := func() error {
		if parentCtx.Err() != nil {
			return parentCtx.Err()
		}
		if jsonMode {
			_ = output.JSONTo(out, map[string]string{"error": "timeout"})
		}
		return clierror.New(clierror.CodeNotReady, "watch timed out", "")
	}
	for {
		if ctx.Err() != nil {
			return timeoutError()
		}
		done, pollErr := poll()
		if ctx.Err() != nil {
			return timeoutError()
		}
		if done {
			return pollErr
		}
		delay := iv
		if pollErr != nil {
			if !retryableWatchError(pollErr) {
				return pollErr
			}
			failureDelay = nextWatchDelay(failureDelay, iv)
			delay = failureDelay
			_, _ = fmt.Fprintf(errOut, "watch retry in %s: %v\n", delay, pollErr)
		} else {
			failureDelay = 0
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return timeoutError()
		case <-timer.C:
		}
	}
}

func watchCmd() *cobra.Command {
	var intervalStr string
	var timeoutStr string

	cmd := &cobra.Command{
		Use:   "watch <id>",
		Short: "Follow a task to a terminal state",
		Long:  "Follow server task state until terminal, blocked, or timeout. Human approval waits are reported once and watching continues through later stages. With --json, progress goes to stderr and the final JSON document goes to stdout.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return watchTask(
				cmd.Context(),
				ctxutil.ActiveContextFrom(cmd.Context()),
				cmd.OutOrStdout(),
				cmd.ErrOrStderr(),
				ctxutil.GlobalFlagsFrom(cmd.Context()).JSON,
				args[0],
				intervalStr,
				timeoutStr,
			)
		},
	}

	cmd.Flags().StringVar(&intervalStr, "interval", "15s", "Poll interval (e.g. 15s, 1m)")
	cmd.Flags().StringVar(&timeoutStr, "timeout", "", "Give up after this duration (e.g. 30m); empty means no timeout")
	return cmd
}
