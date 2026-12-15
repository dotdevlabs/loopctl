package projects

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

const resolvedBody = `{"data":[` +
	`{"type":"resolved_agents","id":"1","attributes":{"stage":"proposed","level":"project"},"relationships":{"agent":{"data":{"type":"agents","id":"7"}},"project":{"data":{"type":"projects","id":"12"}}}},` +
	`{"type":"resolved_agents","id":"2","attributes":{"stage":"planning","level":"fallback"},"relationships":{"agent":{"data":{"type":"agents","id":"9"}},"project":{"data":{"type":"projects","id":"12"}}}}]}`

func TestProjectsResolvedAgents(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/projects/12/resolved_agents" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, resolvedBody)
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := resolvedAgentsCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"STAGE", "AGENT_ID", "LEVEL", "proposed", "project", "planning", "fallback", "7", "9"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	cmd = resolvedAgentsCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", true, &out))
	if err := cmd.RunE(cmd, []string{"12"}); err != nil || !strings.Contains(out.String(), `"level": "fallback"`) {
		t.Errorf("json output: %v\n%s", err, out.String())
	}
}

func TestProjectsResolvedAgents404(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"404","detail":"project not found"}]}`)
	}))
	defer ts.Close()
	cmd := resolvedAgentsCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	if err := cmd.RunE(cmd, []string{"x"}); err == nil || !strings.Contains(err.Error(), "project not found") {
		t.Errorf("want 404 message, got %v", err)
	}
}

func TestProjectsStageAgentsRegistered(t *testing.T) {
	cmd := NewCmd()
	sub, _, err := cmd.Find([]string{"stage-agents", "set"})
	if err != nil || sub.Name() != "set" {
		t.Fatalf("projects stage-agents set not registered: %v", err)
	}
	if _, _, err := cmd.Find([]string{"resolved-agents"}); err != nil {
		t.Fatalf("resolved-agents not registered: %v", err)
	}
}

const projectWithAgents = `{"data":{"type":"projects","id":"12","attributes":{"name":"proj","display_name":"Proj","git_repo_url":"https://example.test/r.git","git_branch":"main","webhook_url":null,"webhook_secret_configured":false,"created_at":"2026-01-01T00:00:00Z"},"relationships":{"platform":{"data":{"type":"platforms","id":"3"}},"default_agent":{"data":{"type":"agents","id":"21"}},"fallback_agent":{"data":{"type":"agents","id":"22"}}}}}`

func captureServer(t *testing.T, status int, resp string, body *string, method *string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			b, _ := io.ReadAll(r.Body)
			*body, *method = string(b), r.Method
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, resp)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestProjectsDefaultAgentUpdate(t *testing.T) {
	var body, method string
	ts := captureServer(t, 200, projectWithAgents, &body, &method)
	var out bytes.Buffer
	cmd := updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	_ = cmd.Flags().Set("default-agent-id", "21")
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	if body != `{"project":{"default_agent_id":21}}` || method != http.MethodPatch {
		t.Errorf("request = %s %s", method, body)
	}
	for _, want := range []string{"DEFAULT_AGENT", "FALLBACK_AGENT", "21", "22"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestProjectsDefaultAgentClear(t *testing.T) {
	var body, method string
	ts := captureServer(t, 200, projectWithAgents, &body, &method)
	cmd := updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("clear-default-agent", "true")
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	if body != `{"project":{"default_agent_id":null}}` {
		t.Errorf("body = %s", body)
	}
}

func TestProjectsDefaultAgentConflict(t *testing.T) {
	var body, method string
	ts := captureServer(t, 200, projectWithAgents, &body, &method)
	cmd := updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("clear-default-agent", "true")
	_ = cmd.Flags().Set("default-agent-id", "21")
	err := cmd.RunE(cmd, []string{"12"})
	if err == nil || !strings.Contains(err.Error(), "cannot combine --default-agent-id and --clear-default-agent") {
		t.Errorf("want conflict error, got %v", err)
	}
	if method != "" {
		t.Error("request was sent")
	}
}

func TestProjectsDefaultAgentUpdate422(t *testing.T) {
	var body, method string
	ts := captureServer(t, 422, `{"errors":[{"status":"422","detail":"default agent is not available"}]}`, &body, &method)
	cmd := updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("default-agent-id", "99")
	if err := cmd.RunE(cmd, []string{"12"}); err == nil || !strings.Contains(err.Error(), "default agent is not available") {
		t.Errorf("want 422 message, got %v", err)
	}
}

func TestProjectsDefaultAgentCreate(t *testing.T) {
	for _, repo := range []string{"acme/new", "acme/existing"} {
		var body, method string
		ts := captureServer(t, 201, projectWithAgents, &body, &method)
		var out bytes.Buffer
		cmd := createCmd()
		cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
		_ = cmd.Flags().Set("name", "Proj")
		_ = cmd.Flags().Set("platform-id", "3")
		_ = cmd.Flags().Set("default-agent-id", "21")
		_ = cmd.Flags().Set("repo", repo)
		if err := cmd.RunE(cmd, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, `"default_agent_id":21`) {
			t.Errorf("repo=%q body = %s", repo, body)
		}
		if !strings.Contains(out.String(), "21") || !strings.Contains(out.String(), "22") {
			t.Errorf("output missing agents:\n%s", out.String())
		}
	}
}

func TestProjectsCreateOmitsDefaultAgentWhenUnset(t *testing.T) {
	var body, method string
	ts := captureServer(t, 201, projectWithAgents, &body, &method)
	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("name", "Proj")
	_ = cmd.Flags().Set("platform-id", "3")
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "default_agent_id") {
		t.Errorf("body sent default_agent_id: %s", body)
	}
}

func TestProjectsDefaultAgentCreate422(t *testing.T) {
	var body, method string
	ts := captureServer(t, 422, `{"errors":[{"status":"422","detail":"default agent is not available"}]}`, &body, &method)
	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("name", "Proj")
	_ = cmd.Flags().Set("platform-id", "3")
	_ = cmd.Flags().Set("default-agent-id", "99")
	if err := cmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "default agent is not available") {
		t.Errorf("want 422 message, got %v", err)
	}
}

func TestProjectsDefaultAgentGetAndListShowAgents(t *testing.T) {
	var body, method string
	ts := captureServer(t, 200, projectWithAgents, &body, &method)
	var out bytes.Buffer
	cmd := getCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "DEFAULT_AGENT") || !strings.Contains(out.String(), "21") || !strings.Contains(out.String(), "22") {
		t.Errorf("get output:\n%s", out.String())
	}

	list := captureServer(t, 200, `{"data":[`+strings.TrimSuffix(strings.TrimPrefix(projectWithAgents, `{"data":`), `}`)+`]}`, &body, &method)
	out.Reset()
	lc := listCmd()
	lc.SetContext(makeCtx(t, list.URL, "tok", false, &out))
	if err := lc.RunE(lc, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "FALLBACK_AGENT") || !strings.Contains(out.String(), "22") {
		t.Errorf("list output:\n%s", out.String())
	}
}

func TestConformanceDefaultAgentRequests(t *testing.T) {
	endpoints, err := schema.Load()
	if err != nil {
		t.Skipf("cannot load schema: %v", err)
	}
	var violations []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		violations = append(violations, schema.CheckRequest(r, endpoints)...)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, projectWithAgents)
	}))
	defer ts.Close()
	cmd := updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("default-agent-id", "21")
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	cmd = updateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("clear-default-agent", "true")
	if err := cmd.RunE(cmd, []string{"12"}); err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Errorf("conformance violations: %v", violations)
	}
}
