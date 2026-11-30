package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

const defaultAgentBody = `{"data":{"type":"agents","id":"7","attributes":{"name":"Claude Agent","slug":"claude-agent","install_command":null,"launch_command":"claude --run","credentials_schema":[]},"links":{"self":"/api/agents/7"}}}`

func TestDefaultShowsAgent(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/default_agent" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, defaultAgentBody)
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := defaultCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("default failed: %v", err)
	}
	for _, want := range []string{"7", "Claude Agent", "claude --run"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestDefaultJSONAndUnauthorized(t *testing.T) {
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = fmt.Fprint(w, defaultAgentBody)
			return
		}
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"401","title":"Unauthorized","detail":"bad token"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := defaultCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", true, &out))
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("default json failed: %v", err)
	}
	var env struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil || env.ID != "7" {
		t.Errorf("json envelope not emitted: %v\n%s", err, out.String())
	}

	status = http.StatusUnauthorized
	cmd = defaultCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	if err := cmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "bad token") {
		t.Errorf("want 401 error with detail, got %v", err)
	}
}

func TestSetDefaultSendsBodyAndPrintsAgent(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/default_agent" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("content type = %q", ct)
		}
		var body struct {
			DefaultAgent map[string]json.Number `json:"default_agent"`
		}
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil || len(body.DefaultAgent) != 1 || body.DefaultAgent["agent_id"] != "7" {
			t.Errorf("bad body: %+v, %v", body, err)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, defaultAgentBody)
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := setDefaultCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, []string{"7"}); err != nil {
		t.Fatalf("set-default failed: %v", err)
	}
	for _, want := range []string{"7", "Claude Agent", "claude --run"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	cmd = setDefaultCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", true, &out))
	if err := cmd.RunE(cmd, []string{"7"}); err != nil || !strings.Contains(out.String(), `"id": "7"`) {
		t.Errorf("json output: %v\n%s", err, out.String())
	}
}

func TestSetDefaultDryRunSendsNothing(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "", false, &out)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})
	cmd := setDefaultCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, []string{"7"}); err != nil {
		t.Fatalf("dry run failed: %v", err)
	}
	if hits.Load() != 0 {
		t.Errorf("dry run sent %d requests", hits.Load())
	}
	want := `dry-run: would PATCH /api/default_agent {"default_agent":{"agent_id":7}}`
	if !strings.Contains(out.String(), want) {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

func TestSetDefaultAPIErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		detail string
	}{{403, "Only an account owner may do this."}, {422, "Agent not found in this account."}} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/vnd.api+json")
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprintf(w, `{"errors":[{"status":"%d","title":"Error","detail":%q}]}`, tc.status, tc.detail)
		}))
		var out bytes.Buffer
		cmd := setDefaultCmd()
		cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
		err := cmd.RunE(cmd, []string{"7"})
		ts.Close()
		if err == nil || !strings.Contains(err.Error(), tc.detail) {
			t.Errorf("status %d: error = %v, want detail %q", tc.status, err, tc.detail)
		}
	}
}

func TestSetDefaultRejectsNonInteger(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer ts.Close()
	for _, id := range []string{"abc", "1.5"} {
		var out bytes.Buffer
		cmd := setDefaultCmd()
		cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
		if err := cmd.RunE(cmd, []string{id}); err == nil {
			t.Errorf("id %q: expected usage error", id)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("requests sent for invalid ids: %d", hits.Load())
	}
}

func TestDefaultCommandsRegisteredAndCovered(t *testing.T) {
	root := NewCmd()
	for _, name := range []string{"default", "set-default"} {
		if c, _, err := root.Find([]string{name}); err != nil || c.Name() != name {
			t.Errorf("subcommand %q not registered", name)
		}
	}
	for key, want := range map[schema.OperationKey]string{
		{Method: "GET", Path: "/api/default_agent"}:   "agents default",
		{Method: "PATCH", Path: "/api/default_agent"}: "agents set-default",
	} {
		if got := schema.Covered[key].Command; got != want {
			t.Errorf("Covered[%v] = %q, want %q", key, got, want)
		}
	}
}
