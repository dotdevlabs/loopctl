package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/dotdevlabs/ctlkit/pkg/airef"
	"github.com/dotdevlabs/ctlkit/pkg/root"
	"github.com/dotdevlabs/ctlkit/pkg/root/roottest"
	"github.com/spf13/cobra"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

func buildRoot() *cobra.Command {
	return root.New(rootConfig())
}

func TestRootHasGlobalFlags(t *testing.T) {
	cmd := buildRoot()
	flags := []string{"json", "context", "dry-run", "format", "verbose"}
	for _, name := range flags {
		if cmd.PersistentFlags().Lookup(name) == nil {
			t.Errorf("missing persistent flag --%s", name)
		}
	}
}

func TestRootHasResourceCommands(t *testing.T) {
	cmd := buildRoot()
	names := map[string]bool{}
	for _, sub := range cmd.Commands() {
		names[sub.Name()] = true
	}
	for _, want := range []string{"onboard", "projects", "tasks", "task-kinds", "pipelines", "platforms", "schema", "usage"} {
		if !names[want] {
			t.Errorf("missing subcommand %q", want)
		}
	}
}

func TestRootHasBuiltinCommands(t *testing.T) {
	cmd := buildRoot()
	names := map[string]bool{}
	for _, sub := range cmd.Commands() {
		names[sub.Name()] = true
	}
	for _, want := range []string{"auth", "context", "version", "ai"} {
		if !names[want] {
			t.Errorf("missing builtin command %q", want)
		}
	}
}

// runAI executes the real root with the given args and returns stdout.
func runAI(t *testing.T, args ...string) string {
	t.Helper()
	cmd := buildRoot()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v failed: %v", args, err)
	}
	return out.String()
}

func findCommand(cmds []airef.CommandRef, use string) *airef.CommandRef {
	for i := range cmds {
		if strings.Fields(cmds[i].Use)[0] == use {
			return &cmds[i]
		}
	}
	return nil
}

const reworkWorkflowName = "Request task rework with a comment"
const reworkExample = `loopctl tasks comments create <task-id> --body "/rework <description of the change>"`

func assertReworkDescription(t *testing.T, got string) {
	t.Helper()
	for _, want := range []string{
		"starting with /rework followed by a description of the change",
		"At a human gate, the request sends the task back for rework",
		"stops the agent session and sends the task back for rework",
		"pending, blocked, completed, or rejected tasks, the server stores the comment and leaves the task unchanged",
		"A bare /rework returns a validation error and the server does not store the comment",
		"without the /rework prefix never start rework",
		"The agent working on the task receives them as guidance",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rework documentation missing %q", want)
		}
	}
}

func TestCommentsCreateHelp(t *testing.T) {
	got := runAI(t, "tasks", "comments", "create", "--help")
	assertReworkDescription(t, got)
	if !strings.Contains(got, reworkExample) {
		t.Errorf("command help missing example %q", reworkExample)
	}
}

func checkRepositoryGuide(t *testing.T, doc string) {
	t.Helper()
	for _, want := range []string{"background after projects create returns", "REPO_STATE", "projects get <id>", "pending, created or failed", "REPO_FAILURE_REASON", "projects update <id> --repo org/name"} {
		if !strings.Contains(doc, want) {
			t.Errorf("project repository guidance missing %q", want)
		}
	}
}

func TestAIJSON(t *testing.T) {
	dec := json.NewDecoder(strings.NewReader(runAI(t, "ai", "--json")))
	dec.DisallowUnknownFields()
	var ref airef.Reference
	if err := dec.Decode(&ref); err != nil {
		t.Fatalf("ai --json is not an airef.Reference: %v", err)
	}
	if ref.Product != "loopctl" {
		t.Errorf("product = %q, want loopctl", ref.Product)
	}
	if len(ref.Commands) == 0 {
		t.Fatal("no commands in reference")
	}
	if !reflect.DeepEqual(ref.Workflows, loopWorkflows()) {
		t.Errorf("workflows differ from loopWorkflows()")
	}

	tasksRef := findCommand(ref.Commands, "tasks")
	if tasksRef == nil {
		t.Fatal("tasks command missing")
	}
	if findCommand(tasksRef.Subcommands, "approve") == nil {
		t.Error("tasks approve missing from JSON reference")
	}
	agentsRef := findCommand(ref.Commands, "agents")
	if agentsRef == nil {
		t.Fatal("agents command missing")
	}
	for _, name := range []string{"default", "set-default"} {
		if findCommand(agentsRef.Subcommands, name) == nil {
			t.Errorf("agents %s missing from JSON reference", name)
		}
	}
	stageAgentsRef := findCommand(ref.Commands, "stage-agents")
	if stageAgentsRef == nil {
		t.Fatal("stage-agents command missing")
	}
	for _, name := range []string{"list", "set", "clear"} {
		if findCommand(stageAgentsRef.Subcommands, name) == nil {
			t.Errorf("stage-agents %s missing from JSON reference", name)
		}
	}
	projectsRef := findCommand(ref.Commands, "projects")
	if projectsRef == nil {
		t.Fatal("projects command missing")
	}
	for _, verb := range []string{"create", "update"} {
		sub := findCommand(projectsRef.Subcommands, verb)
		if sub == nil {
			t.Fatalf("projects %s missing", verb)
		}
		var usage string
		for _, flag := range sub.Flags {
			if flag.Name == "repo" {
				usage = flag.Usage
			}
		}
		checkRepositoryGuide(t, usage)
	}
	projectStageAgents := findCommand(projectsRef.Subcommands, "stage-agents")
	if projectStageAgents == nil {
		t.Fatal("projects stage-agents missing from JSON reference")
	}
	for _, name := range []string{"list", "set", "clear"} {
		if findCommand(projectStageAgents.Subcommands, name) == nil {
			t.Errorf("projects stage-agents %s missing from JSON reference", name)
		}
	}
	if findCommand(projectsRef.Subcommands, "resolved-agents") == nil {
		t.Error("projects resolved-agents missing from JSON reference")
	}
	comments := findCommand(tasksRef.Subcommands, "comments")
	if comments == nil {
		t.Fatal("tasks comments missing")
	}
	commentCreate := findCommand(comments.Subcommands, "create")
	if commentCreate == nil {
		t.Fatal("tasks comments create missing")
	}
	assertReworkDescription(t, commentCreate.Long)
	reworkIndex := slices.IndexFunc(ref.Workflows, func(workflow airef.Workflow) bool {
		return workflow.Name == reworkWorkflowName
	})
	if reworkIndex < 0 {
		t.Fatalf("JSON missing workflow %q", reworkWorkflowName)
	}
	reworkWorkflow := ref.Workflows[reworkIndex]
	assertReworkDescription(t, reworkWorkflow.Description)
	if !slices.Equal(reworkWorkflow.Steps, []string{"`" + reworkExample + "`"}) {
		t.Errorf("rework workflow steps = %q, want the example as inline code", reworkWorkflow.Steps)
	}
	create := findCommand(tasksRef.Subcommands, "create")
	if create == nil {
		t.Fatal("tasks create missing")
	}
	required := map[string]bool{}
	for _, f := range create.Flags {
		required[f.Name] = f.Required
	}
	for _, name := range []string{"project-id", "kind", "title", "description"} {
		if !required[name] {
			t.Errorf("flag --%s should be marked required", name)
		}
	}
	if req, ok := required["depends-on"]; !ok || req {
		t.Errorf("flag --depends-on should exist and be optional (present=%v required=%v)", ok, req)
	}
}

func TestAIMarkdown(t *testing.T) {
	got := runAI(t, "ai")
	if json.Valid([]byte(got)) {
		t.Errorf("expected markdown, got JSON:\n%s", got)
	}
	wfs := loopWorkflows()
	for _, want := range []string{"# loopctl Command Reference", "## Common Workflows", wfs[0].Name} {
		if !strings.Contains(got, want) {
			t.Errorf("markdown missing %q; got:\n%s", want, got)
		}
	}
	_, tasksSection, _ := strings.Cut(got, "\n## tasks\n")
	tasksSection, _, _ = strings.Cut(tasksSection, "\n## ")
	if !strings.Contains(tasksSection, "### approve <id>\n\nApprove the current human gate of a task") {
		t.Error("tasks approve missing from Markdown reference")
	}
	_, agentsSection, _ := strings.Cut(got, "\n## agents\n")
	agentsSection, _, _ = strings.Cut(agentsSection, "\n## ")
	for _, want := range []string{"### default\n", "### set-default <id>\n"} {
		if !strings.Contains(agentsSection, want) {
			t.Errorf("agents section missing %q in Markdown reference", want)
		}
	}
	_, stageSection, _ := strings.Cut(got, "\n## stage-agents\n")
	stageSection, _, _ = strings.Cut(stageSection, "\n## ")
	for _, want := range []string{"### list\n", "### set <stage> <agent-id>\n", "### clear <stage>\n"} {
		if !strings.Contains(stageSection, want) {
			t.Errorf("stage-agents section missing %q in Markdown reference", want)
		}
	}
	_, projectsSection, _ := strings.Cut(got, "\n## projects\n")
	projectsSection, _, _ = strings.Cut(projectsSection, "\n## ")
	for _, heading := range []string{"### create\n", "### update <id>\n"} {
		_, section, _ := strings.Cut(projectsSection, heading)
		section, _, _ = strings.Cut(section, "\n### ")
		checkRepositoryGuide(t, section)
	}
	for _, want := range []string{"### resolved-agents <project-id>\n", "### stage-agents\n", "#### set <project-id> <stage> <agent-id>\n"} {
		if !strings.Contains(projectsSection, want) {
			t.Errorf("projects section missing %q in Markdown reference", want)
		}
	}
	if !strings.Contains(got, "| yes |") {
		t.Errorf("markdown missing a required-flag row; got:\n%s", got)
	}
}

func TestAIUsage(t *testing.T) {
	const example = "loopctl usage --from 2026-11-01 --to 2026-11-15 --daily"
	markdown := runAI(t, "ai")
	if !strings.Contains(markdown, "## usage\n") || !strings.Contains(markdown, "Show billable compute usage for the current account") {
		t.Error("usage command missing from the Markdown reference")
	}
	for _, name := range []string{"from", "to", "daily"} {
		if !strings.Contains(markdown, "| --"+name+" |") {
			t.Errorf("--%s missing from the Markdown reference", name)
		}
	}
	if !strings.Contains(runAI(t, "usage", "--help"), example) {
		t.Error("usage example missing from help")
	}
	var ref airef.Reference
	if err := json.Unmarshal([]byte(runAI(t, "ai", "--json")), &ref); err != nil {
		t.Fatal(err)
	}
	usage := findCommand(ref.Commands, "usage")
	if usage == nil || !strings.Contains(usage.Examples, example) {
		t.Fatal("usage command or example missing from the JSON reference")
	}
	flags := make(map[string]airef.FlagRef)
	for _, flag := range usage.Flags {
		flags[flag.Name] = flag
	}
	periodSchema, err := schema.SpecSchema("#/components/schemas/UsageDateOrTime", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"from", "to"} {
		flag := flags[name]
		var compact bytes.Buffer
		if err := json.Compact(&compact, flag.Schema); err != nil {
			t.Fatalf("invalid schema for --%s: %v", name, err)
		}
		if flag.Type != "string" || flag.Required || compact.String() != periodSchema {
			t.Errorf("unexpected metadata for --%s: %+v", name, flag)
		}
	}
	if flag := flags["daily"]; flag.Type != "bool" || flag.Required {
		t.Errorf("unexpected metadata for --daily: %+v", flag)
	}
}

func TestUsageInvalidPeriodExit(t *testing.T) {
	const invalidDate = "2026-11-31"
	const detail = "from is not a valid calendar date"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/usage" || r.URL.Query().Get("from") != invalidDate {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"errors":[{"status":"400","title":"Invalid period","detail":%q}]}`, detail)
	}))
	defer server.Close()

	binary := filepath.Join(t.TempDir(), "loopctl")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build loopctl: %v\n%s", err, out)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LOOPCTL_CONTEXT", "")
	t.Setenv("LOOPCTL_BASE_URL", server.URL)
	cmd := exec.CommandContext(t.Context(), binary, "usage", "--token", "usage-test-token", "--from", invalidDate)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(stderr.String(), detail) || len(stdout) != 0 {
		t.Fatalf("want API detail on stderr and exit 1, got stdout=%q stderr=%q error=%v", stdout, stderr.String(), err)
	}
}

func TestTasksApproveRefusalExit(t *testing.T) {
	const detail = "Human gate approval requires a user."
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/tasks/1/gate_approval" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, `{"errors":[{"status":"403","detail":%q}]}`, detail)
	}))
	defer server.Close()

	binary := filepath.Join(t.TempDir(), "loopctl")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build loopctl: %v\n%s", err, out)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LOOPCTL_CONTEXT", "")
	t.Setenv("LOOPCTL_BASE_URL", server.URL)
	cmd := exec.CommandContext(t.Context(), binary, "tasks", "approve", "1", "--token", "approval-test-token")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(stderr.String(), detail) || len(stdout) != 0 {
		t.Fatalf("want API detail on stderr and exit 1, got stdout=%q stderr=%q error=%v", stdout, stderr.String(), err)
	}
}

func TestAIReworkMarkdown(t *testing.T) {
	_, workflow, found := strings.Cut(runAI(t, "ai"), reworkWorkflowName)
	if !found {
		t.Fatalf("Markdown missing workflow %q", reworkWorkflowName)
	}
	workflow, _, _ = strings.Cut(workflow, "\n### ")
	assertReworkDescription(t, workflow)
	if !strings.Contains(workflow, "`"+reworkExample+"`") {
		t.Errorf("rework workflow missing example %q", reworkExample)
	}
}

func TestLoopWorkflows(t *testing.T) {
	wfs := loopWorkflows()
	if len(wfs) == 0 {
		t.Fatal("expected at least one workflow")
	}
	for _, wf := range wfs {
		if wf.Name == "" {
			t.Error("workflow missing name")
		}
		if len(wf.Steps) == 0 {
			t.Errorf("workflow %q has no steps", wf.Name)
		}
	}
}

// flagsByPath flattens the reference into "cmd sub sub" -> flag name -> FlagRef.
func flagsByPath(cmds []airef.CommandRef, prefix string, out map[string]map[string]airef.FlagRef) {
	for _, c := range cmds {
		path := strings.TrimSpace(prefix + " " + strings.Fields(c.Use)[0])
		m := map[string]airef.FlagRef{}
		for _, f := range c.Flags {
			m[f.Name] = f
		}
		out[path] = m
		flagsByPath(c.Subcommands, path, out)
	}
}

func aiFlags(t *testing.T) map[string]map[string]airef.FlagRef {
	t.Helper()
	var ref airef.Reference
	if err := json.Unmarshal([]byte(runAI(t, "ai", "--json")), &ref); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]airef.FlagRef{}
	flagsByPath(ref.Commands, "", out)
	return out
}

func TestAIWebhookFlags(t *testing.T) {
	flags := aiFlags(t)["projects update"]
	text := runAI(t, "ai")
	for _, name := range []string{"webhook-url", "webhook-signing-secret", "webhook-signing-secret-stdin", "disable-webhook"} {
		if _, ok := flags[name]; !ok {
			t.Errorf("JSON reference missing %s", name)
		}
		if !strings.Contains(text, "--"+name) {
			t.Errorf("text reference missing %s", name)
		}
	}
	encoded, err := json.Marshal(flags["webhook-signing-secret-stdin"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "standard input") || !strings.Contains(text, "standard input") {
		t.Fatal("reference must explain standard input")
	}
}

func TestAIApprovalButtonText(t *testing.T) {
	flags := aiFlags(t)
	for _, path := range []string{"pipelines stages add", "pipelines stages update"} {
		flag, ok := flags[path]["approval-button-text"]
		encoded, err := json.Marshal(flag)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || !strings.Contains(string(encoded), "--approval-button-text=") {
			t.Errorf("%s lacks the approval button text flag or its clear syntax", path)
		}
	}
	for _, path := range []string{"pipelines create", "pipelines update"} {
		var stageSchema struct {
			Items struct {
				Properties map[string]struct {
					Type string
				}
			}
		}
		if err := json.Unmarshal(flags[path]["stages"].Schema, &stageSchema); err != nil {
			t.Fatal(err)
		}
		if stageSchema.Items.Properties["approval_button_text"].Type != "string" {
			t.Errorf("%s --stages schema lacks the string approval_button_text property", path)
		}
	}
}

func TestAIJSONFlagEnums(t *testing.T) {
	flags := aiFlags(t)
	todoStatus := []string{"pending", "in_progress", "completed"}
	cases := []struct {
		path, flag string
		want       []string
	}{
		{"tasks todos create", "status", todoStatus},
		{"tasks todos update", "status", todoStatus},
		{"pipelines stages add", "gate", []string{"automated", "human"}},
		{"pipelines stages update", "gate", []string{"automated", "human"}},
		{"pipelines stages add", "on-failure", []string{"rework", "block"}},
		{"pipelines stages update", "on-failure", []string{"rework", "block"}},
		{"environments entries add", "type", []string{"credential", "custom"}},
		{"environments entries change", "type", []string{"credential", "custom"}},
		{"environments entries add", "encoding", []string{"raw", "base64"}},
		{"environments entries change", "encoding", []string{"raw", "base64"}},
		{"topup", "product", []string{"trial", "topup", "subscription_prepay"}},
	}
	for _, c := range cases {
		f, ok := flags[c.path][c.flag]
		if !ok {
			t.Errorf("%s --%s missing", c.path, c.flag)
			continue
		}
		if !reflect.DeepEqual(f.Enum, c.want) {
			t.Errorf("%s --%s enum = %v, want %v", c.path, c.flag, f.Enum, c.want)
		}
	}
	// Open-ended, server-defined flags must not claim a fixed set.
	if f := flags["tasks create"]["kind"]; len(f.Enum) != 0 {
		t.Errorf("tasks create --kind enum = %v, want none", f.Enum)
	}
}

func TestAIJSONFlagSchemas(t *testing.T) {
	flags := aiFlags(t)
	cases := []struct{ path, flag, typ string }{
		{"pipelines create", "stages", "array"},
		{"pipelines update", "stages", "array"},
		{"pipelines stages add", "prompt-sections", "object"},
		{"pipelines stages update", "prompt-sections", "object"},
		{"pipelines stages add", "stage-triggers", "array"},
		{"pipelines stages update", "stage-triggers", "array"},
		{"pipelines stages add", "advance-requirements", "array"},
		{"pipelines stages update", "advance-requirements", "array"},
		{"tasks todos create", "bulk-json", "array"},
	}
	for _, c := range cases {
		f, ok := flags[c.path][c.flag]
		if !ok {
			t.Errorf("%s --%s missing", c.path, c.flag)
			continue
		}
		var s struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(f.Schema, &s); err != nil || s.Type != c.typ {
			t.Errorf("%s --%s schema = %s (type %q err %v), want type %q", c.path, c.flag, f.Schema, s.Type, err, c.typ)
		}
	}
}

// specNode walks the raw embedded spec YAML along a pointer, independently of
// the production helpers: first match wins on repeated keys, and a segment
// absent from a oneOf node is searched in its alternatives.
func specNode(n *yaml.Node, segs []string) []*yaml.Node {
	if len(segs) == 0 {
		return []*yaml.Node{n}
	}
	if n.Kind == yaml.DocumentNode {
		return specNode(n.Content[0], segs)
	}
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == segs[0] {
			return specNode(n.Content[i+1], segs[1:])
		}
	}
	var out []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "oneOf" {
			for _, alt := range n.Content[i+1].Content {
				out = append(out, specNode(alt, segs)...)
			}
		}
	}
	return out
}

func rawSpecEnum(t *testing.T, ptr string) []string {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(schema.FixtureData(), &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range specNode(&doc, strings.Split(ptr, "/")) {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "enum" {
				for _, v := range n.Content[i+1].Content {
					out = append(out, v.Value)
				}
			}
		}
	}
	return out
}

// TestAIJSONFlagsMatchSpec fails when any flag enum differs from the spec copy.
func TestAIJSONFlagsMatchSpec(t *testing.T) {
	flags := aiFlags(t)
	c := "components/schemas/"
	cases := []struct{ path, flag, ptr string }{
		{"tasks todos create", "status", c + "TodoAttributes/properties/status"},
		{"tasks todos update", "status", c + "TodoAttributes/properties/status"},
		{"pipelines stages add", "gate", c + "PipelineStageInput/properties/gate"},
		{"pipelines stages update", "gate", c + "PipelineStageInput/properties/gate"},
		{"pipelines stages add", "on-failure", c + "PipelineStageInput/properties/on_failure"},
		{"pipelines stages update", "on-failure", c + "PipelineStageInput/properties/on_failure"},
		{"environments entries add", "type", c + "EnvironmentEntryAttributes/properties/entry_type"},
		{"environments entries change", "type", c + "EnvironmentEntryAttributes/properties/entry_type"},
		{"environments entries add", "encoding", c + "EnvironmentEntryAttributes/properties/encoding"},
		{"environments entries change", "encoding", c + "EnvironmentEntryAttributes/properties/encoding"},
		{"topup", "product", c + "FundingEnvelopeProduct/properties/kind"},
		{"account credit", "bucket", c + "BalanceCreditAttributes/properties/bucket"},
	}
	mapped := map[string]bool{}
	for _, tc := range cases {
		mapped[tc.path+" --"+tc.flag] = true
		want := rawSpecEnum(t, tc.ptr)
		if len(want) == 0 {
			t.Fatalf("%s: spec has no enum", tc.ptr)
		}
		if got := flags[tc.path][tc.flag].Enum; !reflect.DeepEqual(got, want) {
			t.Errorf("%s --%s enum = %v, spec %v", tc.path, tc.flag, got, want)
		}
	}
	for path, fm := range flags {
		for name, f := range fm {
			if len(f.Enum) > 0 && !mapped[path+" --"+name] {
				t.Errorf("%s --%s has an enum with no spec mapping", path, name)
			}
		}
	}
}

func TestAIJSONStageTriggersSchema(t *testing.T) {
	flags := aiFlags(t)
	for _, path := range []string{"pipelines stages add", "pipelines stages update"} {
		var s struct {
			Type  string `json:"type"`
			Items struct {
				Type                 string   `json:"type"`
				Required             []string `json:"required"`
				AdditionalProperties bool     `json:"additionalProperties"`
				Properties           map[string]struct {
					Type string   `json:"type"`
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"items"`
		}
		if err := json.Unmarshal(flags[path]["stage-triggers"].Schema, &s); err != nil {
			t.Fatal(err)
		}
		it := s.Items
		if s.Type != "array" || it.Type != "object" || it.AdditionalProperties {
			t.Errorf("%s: schema = %s", path, flags[path]["stage-triggers"].Schema)
		}
		if !reflect.DeepEqual(it.Required, []string{"timing", "handler", "config"}) {
			t.Errorf("%s: required = %v", path, it.Required)
		}
		if !reflect.DeepEqual(it.Properties["timing"].Enum, rawSpecEnum(t, "components/schemas/PipelineStageTrigger/properties/timing")) ||
			len(it.Properties["timing"].Enum) != 4 {
			t.Errorf("%s: timing enum = %v", path, it.Properties["timing"].Enum)
		}
		if it.Properties["handler"].Type != "string" || it.Properties["config"].Type != "object" {
			t.Errorf("%s: handler/config = %v", path, it.Properties)
		}
	}
}

// TestBaseURLEnvWithoutContext proves LOOPCTL_BASE_URL alone selects the server.
func TestBaseURLEnvWithoutContext(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("LOOPCTL_CONTEXT", "")
	t.Setenv("LOOPCTL_BASE_URL", srv.URL)
	t.Setenv("LOOPCTL_TOKEN", "tok")
	cmd := buildRoot()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"tasks", "todos", "list", "1", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if hits == 0 {
		t.Fatal("request did not reach LOOPCTL_BASE_URL server")
	}
}

// TestRootBuildsWithDefault uses ctlkit's check that the root builds and a
// clean environment resolves to the built-in default.
func TestRootBuildsWithDefault(t *testing.T) {
	roottest.AssertBuilds(t, rootConfig())
	if got := rootConfig().DefaultBaseURL; got != "https://loopcontrol.ai" {
		t.Errorf("DefaultBaseURL = %q", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestDefaultBaseURLWithTokenOnly proves that with no context file and only
// the token variable set, requests target https://loopcontrol.ai.
func TestDefaultBaseURLWithTokenOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("LOOPCTL_CONTEXT", "")
	t.Setenv("LOOPCTL_BASE_URL", "")
	t.Setenv("LOOPCTL_TOKEN", "tok")

	var got *http.Request
	prev := http.DefaultClient.Transport
	http.DefaultClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/vnd.api+json"}},
			Body:       io.NopCloser(strings.NewReader(`{"data":[]}`)),
			Request:    r,
		}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = prev })

	cmd := buildRoot()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"tasks", "todos", "list", "1", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got == nil {
		t.Fatal("no request sent")
	}
	if got.URL.Scheme != "https" || got.URL.Host != "loopcontrol.ai" {
		t.Errorf("request went to %s://%s, want https://loopcontrol.ai", got.URL.Scheme, got.URL.Host)
	}
	if auth := got.Header.Get("Authorization"); !strings.Contains(auth, "tok") {
		t.Errorf("Authorization = %q, want token", auth)
	}
}
