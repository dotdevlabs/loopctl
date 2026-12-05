package stageagents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dotdevlabs/ctlkit/pkg/config"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

func makeCtx(serverURL string, jsonMode, dryRun bool, out io.Writer) context.Context {
	ctx := ctxutil.WithRenderer(context.Background(), output.New(jsonMode, "", out, io.Discard))
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{JSON: jsonMode, DryRun: dryRun})
	return ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: serverURL, Token: "tok"})
}

const assignment = `{"type":"stage_agent_assignments","id":"1","attributes":{"stage":"planning","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z"},"relationships":{"agent":{"data":{"type":"agents","id":"7"}},"project":{"data":null},"account":{"data":{"type":"accounts","id":"3"}}}}`

type seen struct {
	method, path string
	body         string
}

func server(t *testing.T, status int, resp string) (*httptest.Server, *seen) {
	t.Helper()
	s := &seen{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.method, s.path, s.body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, resp)
	}))
	t.Cleanup(ts.Close)
	return ts, s
}

func runner(project bool, name string) func(ctx context.Context, args ...string) error {
	return func(ctx context.Context, args ...string) error {
		root := NewCmd()
		if project {
			root = NewProjectCmd()
		}
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(io.Discard)
		root.SetArgs(append([]string{name}, args...))
		return root.ExecuteContext(ctx)
	}
}

func TestListAccountAndProject(t *testing.T) {
	for _, project := range []bool{false, true} {
		ts, s := server(t, 200, `{"data":[`+assignment+`]}`)
		var out bytes.Buffer
		args, wantPath := []string{}, "/api/stage_agent_assignments"
		if project {
			args, wantPath = []string{"p 1"}, "/api/projects/p 1/stage_agent_assignments"
		}
		if err := runner(project, "list")(makeCtx(ts.URL, false, false, &out), args...); err != nil {
			t.Fatal(err)
		}
		if s.method != "GET" || s.path != wantPath {
			t.Errorf("request = %s %s, want GET %s", s.method, s.path, wantPath)
		}
		for _, want := range []string{"STAGE", "AGENT_ID", "planning", "7", "2026-12-02T00:00:00Z"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("output missing %q:\n%s", want, out.String())
			}
		}

		out.Reset()
		if err := runner(project, "list")(makeCtx(ts.URL, true, false, &out), args...); err != nil {
			t.Fatal(err)
		}
		var env struct {
			Data []struct{ ID string } `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &env); err != nil || len(env.Data) != 1 || env.Data[0].ID != "1" {
			t.Errorf("json output: %v\n%s", err, out.String())
		}
	}
}

func TestListError(t *testing.T) {
	ts, _ := server(t, 404, `{"errors":[{"status":"404","detail":"project not found"}]}`)
	err := runner(true, "list")(makeCtx(ts.URL, false, false, io.Discard), "nope")
	if err == nil || !strings.Contains(err.Error(), "project not found") {
		t.Errorf("want 404 message, got %v", err)
	}
}

func TestSetAccountAndProject(t *testing.T) {
	for _, project := range []bool{false, true} {
		ts, s := server(t, 200, `{"data":`+assignment+`}`)
		var out bytes.Buffer
		args, wantPath := []string{"planning", "7"}, "/api/stage_agent_assignments/planning"
		if project {
			args, wantPath = []string{"12", "planning", "7"}, "/api/projects/12/stage_agent_assignments/planning"
		}
		if err := runner(project, "set")(makeCtx(ts.URL, false, false, &out), args...); err != nil {
			t.Fatal(err)
		}
		if s.method != "PATCH" || s.path != wantPath || s.body != `{"stage_agent_assignment":{"agent_id":7}}` {
			t.Errorf("request = %s %s %s", s.method, s.path, s.body)
		}
		if !strings.Contains(out.String(), "planning") || !strings.Contains(out.String(), "7") {
			t.Errorf("output: %s", out.String())
		}

		out.Reset()
		if err := runner(project, "set")(makeCtx(ts.URL, true, false, &out), args...); err != nil || !strings.Contains(out.String(), `"stage": "planning"`) {
			t.Errorf("json output: %v\n%s", err, out.String())
		}
	}
}

func TestSetErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{403, `{"errors":[{"status":"403","detail":"only account owners may do this"}]}`, "only account owners"},
		{422, `{"errors":[{"status":"422","detail":"agent is not available"}]}`, "agent is not available"},
		{404, `{"errors":[{"status":"404","detail":"stage not found"}]}`, "stage not found"},
	} {
		ts, _ := server(t, tc.status, tc.body)
		err := runner(false, "set")(makeCtx(ts.URL, false, false, io.Discard), "planning", "7")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("status %d: want %q, got %v", tc.status, tc.want, err)
		}
	}
}

func TestUsageErrorsSendNothing(t *testing.T) {
	ts, s := server(t, 200, `{}`)
	ctx := makeCtx(ts.URL, false, false, io.Discard)
	if err := runner(false, "set")(ctx, "bogus", "7"); err == nil || !strings.Contains(err.Error(), "implementing") {
		t.Errorf("want stage usage error listing stages, got %v", err)
	}
	if err := runner(false, "set")(ctx, "planning", "abc"); err == nil || !strings.Contains(err.Error(), "integer") {
		t.Errorf("want integer error, got %v", err)
	}
	if err := runner(false, "clear")(ctx, "bogus"); err == nil {
		t.Error("want stage usage error on clear")
	}
	if s.method != "" {
		t.Errorf("request was sent: %s %s", s.method, s.path)
	}
}

func TestClearAccountAndProject(t *testing.T) {
	for _, project := range []bool{false, true} {
		ts, s := server(t, 204, "")
		var out bytes.Buffer
		args, wantPath := []string{"reviewing"}, "/api/stage_agent_assignments/reviewing"
		if project {
			args, wantPath = []string{"12", "reviewing"}, "/api/projects/12/stage_agent_assignments/reviewing"
		}
		if err := runner(project, "clear")(makeCtx(ts.URL, false, false, &out), args...); err != nil {
			t.Fatal(err)
		}
		if s.method != "DELETE" || s.path != wantPath || s.body != "" {
			t.Errorf("request = %s %s %q", s.method, s.path, s.body)
		}
	}
}

func TestClearError(t *testing.T) {
	ts, _ := server(t, 403, `{"errors":[{"status":"403","detail":"only account owners may do this"}]}`)
	err := runner(false, "clear")(makeCtx(ts.URL, false, false, io.Discard), "planning")
	if err == nil || !strings.Contains(err.Error(), "only account owners") {
		t.Errorf("want 403 message, got %v", err)
	}
}

func TestDryRunSendsNothing(t *testing.T) {
	ts, s := server(t, 200, `{}`)
	var out bytes.Buffer
	ctx := makeCtx(ts.URL, false, true, &out)
	cmd := SetCmd("/api/stage_agent_assignments", false)
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, []string{"planning", "7"}); err != nil {
		t.Fatal(err)
	}
	clr := ClearCmd("/api/projects/%s/stage_agent_assignments", true)
	clr.SetContext(ctx)
	clr.SetOut(&out)
	if err := clr.RunE(clr, []string{"3", "planning"}); err != nil {
		t.Fatal(err)
	}
	if s.method != "" {
		t.Errorf("dry-run sent %s %s", s.method, s.path)
	}
	for _, want := range []string{"would PATCH /api/stage_agent_assignments/planning", "would DELETE /api/projects/3/stage_agent_assignments/planning"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry-run output missing %q:\n%s", want, out.String())
		}
	}
}

func TestConformanceSetRequest(t *testing.T) {
	spec, err := schema.Load()
	if err != nil {
		t.Skipf("spec unavailable: %v", err)
	}
	var violations []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		violations = schema.CheckRequest(r, spec)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":`+assignment+`}`)
	}))
	defer ts.Close()
	if err := runner(true, "set")(makeCtx(ts.URL, false, false, io.Discard), "12", "planning", "7"); err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Errorf("conformance violations: %v", violations)
	}
}
