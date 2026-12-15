package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/dotdevlabs/ctlkit/pkg/airef"
	"github.com/dotdevlabs/ctlkit/pkg/clierror"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/root"
	"github.com/dotdevlabs/ctlkit/pkg/version"

	"github.com/dotdevlabs/loopctl/internal/account"
	"github.com/dotdevlabs/loopctl/internal/agents"
	"github.com/dotdevlabs/loopctl/internal/agentsizes"
	"github.com/dotdevlabs/loopctl/internal/apiclient"
	"github.com/dotdevlabs/loopctl/internal/credentials"
	"github.com/dotdevlabs/loopctl/internal/environments"
	"github.com/dotdevlabs/loopctl/internal/onboard"
	"github.com/dotdevlabs/loopctl/internal/pipelines"
	"github.com/dotdevlabs/loopctl/internal/platforms"
	"github.com/dotdevlabs/loopctl/internal/projects"
	"github.com/dotdevlabs/loopctl/internal/schema"
	"github.com/dotdevlabs/loopctl/internal/stageagents"
	"github.com/dotdevlabs/loopctl/internal/taskkinds"
	"github.com/dotdevlabs/loopctl/internal/tasks"
	"github.com/dotdevlabs/loopctl/internal/topup"
	"github.com/dotdevlabs/loopctl/internal/usage"
)

// defaultBaseURL is the built-in server address; ctlkit resolves context,
// LOOPCTL_BASE_URL override and this default.
const defaultBaseURL = "https://loopcontrol.ai"

// rootConfig returns the root command configuration shared by main and tests.
func rootConfig() root.BuildConfig {
	return root.BuildConfig{
		Product:        "loopctl",
		Short:          "CLI for managing LoopControl",
		Version:        version.Current("loopctl"),
		DefaultBaseURL: defaultBaseURL,
		Commands: []*cobra.Command{
			account.NewCmd(),
			agents.NewCmd(),
			agentsizes.NewCmd(),
			credentials.NewCmd(),
			environments.NewCmd(),
			onboard.NewCmd(defaultBaseURL),
			platforms.NewCmd(),
			pipelines.NewCmd(),
			projects.NewCmd(),
			schema.NewCmd(),
			stageagents.NewCmd(),
			tasks.NewCmd(),
			taskkinds.NewCmd(),
			topup.NewCmd(),
			usage.NewCmd(),
		},
		Workflows: loopWorkflows(),
	}
}

func main() {
	cmd := root.New(rootConfig())

	// Wrap PersistentPreRunE to inject the verbose writer when --verbose is set.
	prev := cmd.PersistentPreRunE
	cmd.PersistentPreRunE = func(c *cobra.Command, args []string) error {
		if prev != nil {
			if err := prev(c, args); err != nil {
				return err
			}
		}
		ctx := c.Context()
		if ctxutil.GlobalFlagsFrom(ctx).Verbose {
			c.SetContext(apiclient.WithVerbose(ctx, c.ErrOrStderr()))
		}
		return nil
	}

	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if e, ok := err.(*clierror.CLIError); ok && e.Code == clierror.CodeUsage {
			os.Exit(e.ExitCode())
		}
		os.Exit(1)
	}
}

func loopWorkflows() []airef.Workflow {
	return []airef.Workflow{
		{
			Name:        "Create a task and poll its status",
			Description: "Create a task under a project, then retrieve it to check the current status.",
			Steps: []string{
				`loopctl tasks create --project-id <project-id> --kind <kind> --title "My task" --description "Details"`,
				`loopctl tasks get <task-id>`,
			},
		},
		{
			Name:        "List tasks as JSON",
			Description: "Retrieve all account tasks as machine-readable JSON, or filter to one project. Pagination is followed automatically.",
			Steps: []string{
				`loopctl tasks list --json`,
				`loopctl tasks list --project-id <project-id> --json`,
			},
		},
		{
			Name:        "Watch a task to completion",
			Description: "Stream stage transitions of a running task until it completes or is reviewed (exit 0), or is rejected or blocked (non-zero; the blocked reason is shown), or the timeout runs out. Container errors are printed but do not end the watch.",
			Steps: []string{
				`loopctl tasks watch <task-id>`,
				`loopctl tasks watch <task-id> --interval 30s --timeout 60m`,
				`loopctl tasks watch <task-id> --json`,
			},
		},
		{
			Name:        "Request task rework with a comment",
			Description: tasks.CommentCreateDescription,
			Steps:       []string{"`" + tasks.CommentCreateExample + "`"},
		},
		{
			Name:        "Cancel a task",
			Description: "Cancel an in-progress task by its ID.",
			Steps: []string{
				`loopctl tasks cancel <task-id>`,
			},
		},
		{
			Name:        "Inspect task recordings",
			Description: "List recordings for a task, inspect metadata, and retrieve raw content (JSONL transcript or asciinema).",
			Steps: []string{
				`loopctl tasks recordings list <task-id>`,
				`loopctl tasks recordings get <task-id> <recording-id>`,
				`loopctl tasks recordings content <task-id> <recording-id>`,
				`loopctl tasks recordings content <task-id> <recording-id> --output session.cast`,
			},
		},
		{
			Name:        "Update task dependencies",
			Description: "Set, remove, or clear a task's dependency list.",
			Steps: []string{
				`loopctl tasks update <task-id> --depends-on <dep-id>`,
				`loopctl tasks update <task-id> --depends-on <dep1> --depends-on <dep2>`,
				`loopctl tasks update <task-id> --remove-depends-on <dep-id>`,
				`loopctl tasks update <task-id> --clear-depends-on`,
			},
		},
	}
}
