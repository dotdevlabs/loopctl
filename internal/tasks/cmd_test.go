package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dotdevlabs/ctlkit/pkg/config"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"

	"github.com/dotdevlabs/loopctl/internal/apiclient"
)

func makeCtx(t *testing.T, serverURL, token string, jsonMode bool, out io.Writer) context.Context {
	t.Helper()
	renderer := output.New(jsonMode, "", out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{JSON: jsonMode})
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: serverURL, Token: token})
	return ctx
}

func TestTasksList(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tasks" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.RawQuery != "project_id=proj1" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing/wrong auth: %s", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Accept") != "application/vnd.api+json" {
			t.Errorf("expected JSON:API Accept header; got: %s", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t1","attributes":{"project_id":"proj1","kind":"feature","title":"My Task","stage":"planning","status":"open"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "My Task") {
		t.Errorf("output missing task title:\n%s", got)
	}
	if !strings.Contains(got, "t1") {
		t.Errorf("output missing task id:\n%s", got)
	}
}

func TestTasksListJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t1","attributes":{"kind":"bug","title":"Bug Task","stage":"implementing","status":"open"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list json failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"data"`) {
		t.Errorf("expected JSON collection envelope; got:\n%s", got)
	}
	if !strings.Contains(got, "Bug Task") {
		t.Errorf("expected task title in JSON; got:\n%s", got)
	}
}

func TestTasksGet(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tasks/t42" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t42","attributes":{"kind":"feature","title":"Feature Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t42"}); err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if !strings.Contains(out.String(), "Feature Task") {
		t.Errorf("output missing task title:\n%s", out.String())
	}
}

func TestTasksGet404(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"404","detail":"task not found"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"missing"})
	if err == nil {
		t.Fatal("expected error for 404")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not-found message; got: %v", err)
	}
}

func TestTasksCreate(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/tasks" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("expected Content-Type application/json; got: %s", ct)
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t99","attributes":{"project_id":"proj1","kind":"feature","title":"New Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "New Task")
	_ = cmd.Flags().Set("description", "Task details")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if !strings.Contains(gotBody, `"task"`) {
		t.Errorf("expected task wrapper in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, "New Task") {
		t.Errorf("expected title in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, "proj1") {
		t.Errorf("expected project_id in body; got: %s", gotBody)
	}
	if !strings.Contains(out.String(), "t99") {
		t.Errorf("expected created id in output; got: %s", out.String())
	}
}

func TestTasksCreateDryRun(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	renderer := output.New(false, "", &out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Dry Task")
	_ = cmd.Flags().Set("description", "Details")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	if !strings.Contains(out.String(), "dry-run") {
		t.Errorf("expected dry-run message; got: %s", out.String())
	}
}

func TestTasksUpdate(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.URL.Path != "/api/tasks/t1" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"kind":"bug","title":"Original Title","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("implementation-criteria", "Do the thing")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if !strings.Contains(gotBody, `"task"`) {
		t.Errorf("expected task wrapper in patch body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, "implementation_criteria") {
		t.Errorf("expected implementation_criteria in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, "Do the thing") {
		t.Errorf("expected implementation criteria value in body; got: %s", gotBody)
	}
	if strings.Contains(gotBody, "title") {
		t.Errorf("should not include title field; got: %s", gotBody)
	}
	if strings.Contains(gotBody, "kind") {
		t.Errorf("should not include kind field; got: %s", gotBody)
	}
	if !strings.Contains(out.String(), "t1") {
		t.Errorf("expected task id in output; got: %s", out.String())
	}
}

func TestTasksUpdateNoFields(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error when no flags set")
	}
	if !strings.Contains(err.Error(), "no fields to update") {
		t.Errorf("expected usage error; got: %v", err)
	}
}

func TestTasksUpdateVerificationCriteria(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("verification-criteria", "Check that tests pass")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update verification failed: %v", err)
	}
	if !strings.Contains(gotBody, "verification_criteria") {
		t.Errorf("expected verification_criteria in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, "Check that tests pass") {
		t.Errorf("expected criteria value in body; got: %s", gotBody)
	}
}

func TestTasksWatch_Completion(t *testing.T) {
	var taskCallIdx int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			n := atomic.AddInt32(&taskCallIdx, 1)
			stages := []string{"planning", "implementing", "completed"}
			idx := int(n) - 1
			if idx >= len(stages) {
				idx = len(stages) - 1
			}
			_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":%q,"status":%q,"terminal":%t,"pr_number":0}}}`, stages[idx], stages[idx], stages[idx] == "completed")
		case "/api/tasks/t1/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("watch completion failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "stage=implementing") {
		t.Errorf("expected stage=implementing in output:\n%s", got)
	}
	if !strings.Contains(got, "stage=completed") {
		t.Errorf("expected stage=completed in output:\n%s", got)
	}
}

func TestTasksWatch_AlreadyTerminal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":"completed","terminal":true,"status":"completed","pr_number":0}}}`)
		case "/api/tasks/t1/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("watch already-terminal failed: %v", err)
	}
	if !strings.Contains(out.String(), "stage=completed") {
		t.Errorf("expected stage=completed in output:\n%s", out.String())
	}
}

func TestTasksWatch_Rejected(t *testing.T) {
	var taskCallIdx int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			n := atomic.AddInt32(&taskCallIdx, 1)
			stages := []string{"planning", "rejected"}
			idx := int(n) - 1
			if idx >= len(stages) {
				idx = len(stages) - 1
			}
			_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":%q,"status":%q,"terminal":%t,"pr_number":0}}}`, stages[idx], stages[idx], stages[idx] == "completed" || stages[idx] == "rejected")
		case "/api/tasks/t1/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected non-nil error for rejected task")
	}
	if !strings.Contains(err.Error(), "task rejected") {
		t.Errorf("expected 'task rejected' in error; got: %v", err)
	}
}

// watchStub serves a scripted sequence of (task attrs JSON, activities JSON)
// per poll; the last step repeats.
type watchStep struct{ task, acts string }

func watchStub(t *testing.T, id string, steps []watchStep, taskGets *int32) *httptest.Server {
	t.Helper()
	var actGets int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		pick := func(n int32) watchStep {
			i := int(n) - 1
			if i >= len(steps) {
				i = len(steps) - 1
			}
			return steps[i]
		}
		switch r.URL.Path {
		case "/api/tasks/" + id:
			n := atomic.AddInt32(taskGets, 1)
			_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":%q,"attributes":%s}}`, id, pick(n).task)
		case "/api/tasks/" + id + "/activities":
			n := atomic.AddInt32(&actGets, 1)
			_, _ = fmt.Fprintf(w, `{"data":%s}`, pick(n).acts)
		}
	}))
}

const containerErrAct = `[{"type":"task_activities","id":"a1","attributes":{"action":"container.error","details":"Container provisioning timed out","created_at":"2026-01-01T00:00:00Z"}}]`

func runWatch(t *testing.T, url string, jsonMode bool, timeout string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	ctx := makeCtx(t, url, "tok", jsonMode, &out)
	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")
	if timeout != "" {
		_ = cmd.Flags().Set("timeout", timeout)
	}
	err := cmd.RunE(cmd, []string{"t1"})
	return out.String(), err
}

func TestTasksWatch_ExistingContainerErrorBeforeStart(t *testing.T) {
	var gets int32
	ts := watchStub(t, "t1", []watchStep{
		{`{"stage":"implementing"}`, containerErrAct},
		{`{"stage":"implementing"}`, containerErrAct},
		{`{"stage":"completed","terminal":true,"status":"completed"}`, containerErrAct},
	}, &gets)
	defer ts.Close()

	got, err := runWatch(t, ts.URL, false, "")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if atomic.LoadInt32(&gets) < 3 {
		t.Errorf("expected watch to keep polling, got %d task GETs", gets)
	}
	if strings.Contains(got, "container error") {
		t.Errorf("old container error must not be reported as new:\n%s", got)
	}
}

func TestTasksWatch_NewContainerErrorThenStageChange(t *testing.T) {
	var gets int32
	ts := watchStub(t, "t1", []watchStep{
		{`{"stage":"planned"}`, `[]`},
		{`{"stage":"planned"}`, containerErrAct},
		{`{"stage":"implementing"}`, containerErrAct},
		{`{"stage":"completed","terminal":true,"status":"completed"}`, containerErrAct},
	}, &gets)
	defer ts.Close()

	got, err := runWatch(t, ts.URL, false, "")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !strings.Contains(got, "container error: Container provisioning timed out") {
		t.Errorf("expected container error detail in output:\n%s", got)
	}
	if !strings.Contains(got, "stage=implementing") || !strings.Contains(got, "stage=completed") {
		t.Errorf("expected watch to continue through stages:\n%s", got)
	}
}

func TestTasksWatch_ContainerErrorJSONMode(t *testing.T) {
	var gets int32
	ts := watchStub(t, "t1", []watchStep{
		{`{"stage":"planned"}`, `[]`},
		{`{"stage":"completed","terminal":true,"status":"completed"}`, containerErrAct},
	}, &gets)
	defer ts.Close()

	got, err := runWatch(t, ts.URL, true, "")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if strings.Contains(got, "container error") {
		t.Errorf("JSON mode must not print text lines:\n%s", got)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Errorf("expected a single JSON document: %v\n%s", err, got)
	}
}

func TestTasksWatch_Blocked(t *testing.T) {
	cases := []struct {
		name, attrs, want string
		json              bool
	}{
		{"stage", `{"stage":"blocked","status":"blocked","blocked_reason":"needs a human"}`, "needs a human", false},
		{"status", `{"stage":"implementing","status":"blocked","blocked_reason":"needs a human"}`, "needs a human", false},
		{"empty reason", `{"stage":"blocked","status":"blocked"}`, "", false},
		{"json", `{"stage":"blocked","status":"blocked","blocked_reason":"needs a human"}`, "needs a human", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gets int32
			ts := watchStub(t, "t1", []watchStep{{`{"stage":"implementing"}`, `[]`}, {c.attrs, `[]`}}, &gets)
			defer ts.Close()
			got, err := runWatch(t, ts.URL, c.json, "")
			if err == nil {
				t.Fatal("expected error for blocked task")
			}
			if !strings.Contains(err.Error(), "task blocked") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("unexpected error: %v", err)
			}
			if c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("expected reason in output:\n%s", got)
			}
			if c.want == "" && strings.HasSuffix(err.Error(), ":") {
				t.Errorf("dangling colon in error: %v", err)
			}
		})
	}
}

func TestTasksWatch_Reviewed(t *testing.T) {
	var gets int32
	ts := watchStub(t, "t1", []watchStep{{`{"stage":"implementing"}`, `[]`}, {`{"stage":"reviewed"}`, `[]`}, {`{"stage":"merging"}`, `[]`}, {`{"stage":"done","terminal":true,"status":"completed"}`, `[]`}}, &gets)
	defer ts.Close()
	got, err := runWatch(t, ts.URL, false, "")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !strings.Contains(got, "stage=reviewed") {
		t.Errorf("expected stage=reviewed:\n%s", got)
	}
}

func TestTasksWatch_Timeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":"planning","pr_number":0}}}`)
		case "/api/tasks/t1/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10s")
	_ = cmd.Flags().Set("timeout", "50ms")

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected non-nil error for timeout")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected 'timed out' in error; got: %v", err)
	}
}

func TestTasksWatch_JSONMode(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":"completed","terminal":true,"status":"completed","pr_number":0}}}`)
		case "/api/tasks/t1/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("watch json mode failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"id"`) {
		t.Errorf("expected 'id' field in JSON output:\n%s", got)
	}
	if !strings.Contains(got, `"t1"`) {
		t.Errorf("expected task id in JSON output:\n%s", got)
	}
}

func TestTasksWatch_ActivityLine(t *testing.T) {
	var actCallIdx int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/tasks/t1":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"stage":"implementing","pr_number":0}}}`)
		case "/api/tasks/t1/activities":
			n := atomic.AddInt32(&actCallIdx, 1)
			if n == 1 {
				_, _ = fmt.Fprint(w, `{"data":[]}`)
			} else {
				_, _ = fmt.Fprint(w, `{"data":[{"type":"task_activities","id":"a1","attributes":{"action":"container.provisioned","details":"","created_at":"2026-01-01T00:00:00Z"}}]}`)
			}
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := watchCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("interval", "10ms")
	_ = cmd.Flags().Set("timeout", "500ms")

	// Will time out since stage never reaches terminal — that's expected for this test.
	_ = cmd.RunE(cmd, []string{"t1"})

	got := out.String()
	if !strings.Contains(got, "container.provisioned") {
		t.Errorf("expected activity action in output:\n%s", got)
	}
}

func TestTasksCancel(t *testing.T) {
	var gotMethod, gotPath string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing/wrong auth: %s", r.Header.Get("Authorization"))
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) != 0 || r.Header.Get("Content-Type") != "" || r.Header.Get("Accept") != "application/vnd.api+json" {
			t.Errorf("unexpected request body or headers: %q, %v, %v", body, r.Header, err)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"status":"rejected","stage":"rejected"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t/1"}); err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("expected POST; got %s", gotMethod)
	}
	if gotPath != "/api/tasks/t%2F1/cancellation" {
		t.Errorf("unexpected escaped path %s", gotPath)
	}
	if got := out.String(); got != "task t/1: status rejected, stage rejected\n" {
		t.Errorf("unexpected output: %q", got)
	}
}

func TestTasksCancelEmptyBody(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err == nil || !strings.Contains(err.Error(), "contract error") {
		t.Fatalf("expected contract error, got %v", err)
	}
	got := out.String()
	if got != "" {
		t.Errorf("unexpected success output: %s", got)
	}
}

func TestTasksCancelJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"status":"rejected","stage":"rejected"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("cancel JSON failed: %v", err)
	}
	got := out.String()
	var result map[string]string
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || len(result) != 3 || result["id"] != "t1" || result["status"] != "rejected" || result["stage"] != "rejected" {
		t.Errorf("unexpected JSON output %s: %v", got, err)
	}
}

func TestTasksCancelJSONEmptyBody(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err == nil || !strings.Contains(err.Error(), "contract error") {
		t.Fatalf("expected contract error, got %v", err)
	}
	got := out.String()
	if got != "" {
		t.Errorf("unexpected success output: %s", got)
	}
}

func TestCancellationContract(t *testing.T) {
	for _, jsonMode := range []bool{false, true} {
		for _, body := range []string{`{}`, `{"stage":"done"}`, `{"status":"ended"}`, `null`, `{"status":null,"stage":"done"}`, `{"status":"ended","stage":null}`, `{"status":42,"stage":"done"}`, `{"status":"ended","stage":false}`, `{"status":"server-status","stage":"server-stage"}`} {
			t.Run(fmt.Sprintf("%t/%s", jsonMode, body), func(t *testing.T) {
				ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/vnd.api+json")
					if body == "{}" {
						_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1"}}`)
						return
					}
					_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":"t1","attributes":%s}}`, body)
				}))
				defer ts.Close()
				var out bytes.Buffer
				cmd := cancelCmd()
				cmd.SetContext(makeCtx(t, ts.URL, "tok", jsonMode, &out))
				cmd.SetOut(&out)
				err := cmd.RunE(cmd, []string{"t1"})
				if strings.Contains(body, "server-status") {
					if err != nil || !strings.Contains(out.String(), "server-status") || !strings.Contains(out.String(), "server-stage") {
						t.Fatalf("server values not preserved: %v %s", err, &out)
					}
				} else if err == nil || out.Len() != 0 {
					t.Fatalf("expected contract failure without output: %v %s", err, &out)
				}
			})
		}
	}
}

func TestTasksCancelAlreadyFinished(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"Cannot cancel a task that is already rejected."}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error for already-finished task")
	}
	if !strings.Contains(err.Error(), "Cannot cancel a task that is already rejected.") || out.Len() != 0 {
		t.Errorf("expected terminal-state message without success output; got: %v, %s", err, &out)
	}
}

func TestTasksCancelNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"404","detail":"task not found"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"missing"})
	if err == nil {
		t.Fatal("expected error for 404")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not-found message; got: %v", err)
	}
}

func TestTasksCancelDryRun(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	renderer := output.New(false, "", &out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})

	cmd := cancelCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("cancel dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	if !strings.Contains(out.String(), "dry-run") {
		t.Errorf("expected dry-run message; got: %s", out.String())
	}
}

// TestGetJSONAPISingle_ContentNegotiation_AttributesPopulated verifies that
// apiclient.GetJSONAPISingle sends Accept: application/vnd.api+json and that
// the decoded resource has its non-id attributes fully populated.
func TestGetJSONAPISingle_ContentNegotiation_AttributesPopulated(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "application/vnd.api+json" {
			w.Header().Set("Content-Type", "application/vnd.api+json")
			fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"kind":"feature","title":"My Feature Task","stage":"planning","status":"open"}}}`)
		} else {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"t1"}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}

	if !strings.Contains(out.String(), "My Feature Task") {
		t.Errorf("Attributes.Title not decoded — content negotiation broken. Output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "feature") {
		t.Errorf("Attributes.Kind not decoded. Output:\n%s", out.String())
	}
}

// TestGetJSONAPICollection_ContentNegotiation_AttributesPopulated verifies that
// apiclient.GetJSONAPICollection sends Accept: application/vnd.api+json and that
// the decoded collection resources have their non-id attributes fully populated.
func TestGetJSONAPICollection_ContentNegotiation_AttributesPopulated(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "application/vnd.api+json" {
			w.Header().Set("Content-Type", "application/vnd.api+json")
			fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t2","attributes":{"kind":"bug","title":"Regression Fix","stage":"implementing","status":"open"}}]}`)
		} else {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":"t2"}]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}

	if !strings.Contains(out.String(), "Regression Fix") {
		t.Errorf("Attributes.Title not decoded — content negotiation broken. Output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "implementing") {
		t.Errorf("Attributes.Stage not decoded. Output:\n%s", out.String())
	}
}

func TestTasksGetVerbose(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"kind":"feature","title":"My Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out, errBuf bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	ctx = apiclient.WithVerbose(ctx, &errBuf)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("get verbose failed: %v", err)
	}

	verbose := errBuf.String()
	if !strings.Contains(verbose, "GET") {
		t.Errorf("expected GET in verbose output; got: %q", verbose)
	}
	if !strings.Contains(verbose, "/api/tasks/t1") {
		t.Errorf("expected /api/tasks/t1 in verbose output; got: %q", verbose)
	}
	if !strings.Contains(verbose, "200") {
		t.Errorf("expected status 200 in verbose output; got: %q", verbose)
	}
}

func makeCreateWatchServer(t *testing.T, taskStages []string) (*httptest.Server, *int32) {
	t.Helper()
	var taskCallIdx int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"project_id":"proj1","kind":"feature","title":"Watch Task","stage":"planning","status":"open"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew":
			n := atomic.AddInt32(&taskCallIdx, 1)
			idx := int(n) - 1
			if idx >= len(taskStages) {
				idx = len(taskStages) - 1
			}
			_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"stage":%q,"status":%q,"terminal":%t,"pr_number":0}}}`, taskStages[idx], taskStages[idx], taskStages[idx] == "completed" || taskStages[idx] == "rejected")
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	return ts, &taskCallIdx
}

func TestTasksCreateWatch_Completion(t *testing.T) {
	ts, _ := makeCreateWatchServer(t, []string{"planning", "implementing", "completed"})
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Watch Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("watch", "true")
	_ = cmd.Flags().Set("interval", "10ms")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create --watch completion failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "tnew") {
		t.Errorf("expected created task id 'tnew' in output:\n%s", got)
	}
	if !strings.Contains(got, "stage=completed") {
		t.Errorf("expected stage=completed in watch output:\n%s", got)
	}
}

func TestTasksCreateWatch_WithoutFlag(t *testing.T) {
	var watchCalled bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"project_id":"proj1","kind":"feature","title":"No Watch","stage":"planning","status":"open"}}}`)
		default:
			watchCalled = true
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "No Watch")
	_ = cmd.Flags().Set("description", "Details")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create without --watch failed: %v", err)
	}
	if watchCalled {
		t.Error("create without --watch should not poll the task endpoint")
	}
	if !strings.Contains(out.String(), "tnew") {
		t.Errorf("expected task id in output:\n%s", out.String())
	}
}

func TestTasksCreateWatch_Rejected(t *testing.T) {
	ts, _ := makeCreateWatchServer(t, []string{"planning", "rejected"})
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Watch Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("watch", "true")
	_ = cmd.Flags().Set("interval", "10ms")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected non-nil error for rejected task")
	}
	if !strings.Contains(err.Error(), "task rejected") {
		t.Errorf("expected 'task rejected' in error; got: %v", err)
	}
}

func TestTasksCreateWatch_ExistingContainerErrorThenBlocked(t *testing.T) {
	var taskGets int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"project_id":"proj1","kind":"feature","title":"Watch Task","stage":"planning","status":"open"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew":
			stage := "implementing"
			if atomic.AddInt32(&taskGets, 1) > 2 {
				stage = "blocked"
			}
			_, _ = fmt.Fprintf(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"stage":%q,"status":%q,"blocked_reason":"stuck on review","pr_number":0}}}`, stage, stage)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew/activities":
			_, _ = fmt.Fprint(w, `{"data":[{"type":"task_activities","id":"a1","attributes":{"action":"container.error","details":"OOM killed","created_at":"2026-01-01T00:00:00Z"}}]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Watch Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("watch", "true")
	_ = cmd.Flags().Set("interval", "10ms")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected non-nil error for blocked task")
	}
	if !strings.Contains(err.Error(), "task blocked: stuck on review") {
		t.Errorf("expected blocked reason in error; got: %v", err)
	}
	if atomic.LoadInt32(&taskGets) < 3 {
		t.Errorf("existing container.error must not end the watch; task GETs=%d", taskGets)
	}
}

func TestTasksCreateWatch_JSONMode(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"project_id":"proj1","kind":"feature","title":"Watch Task","stage":"planning","status":"open"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"stage":"completed","terminal":true,"status":"completed","pr_number":0}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Watch Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("watch", "true")
	_ = cmd.Flags().Set("interval", "10ms")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create --watch JSON mode failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"id"`) {
		t.Errorf("expected 'id' field in JSON output:\n%s", got)
	}
	if !strings.Contains(got, `"tnew"`) {
		t.Errorf("expected task id in JSON output:\n%s", got)
	}
}

func TestTasksCreateWithDependsOn(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t99","attributes":{"project_id":"proj1","kind":"feature","title":"Dep Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Dep Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("depends-on", "t2")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create with depends-on failed: %v", err)
	}
	if !strings.Contains(gotBody, `"depends_on"`) {
		t.Errorf("expected depends_on in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, `"t2"`) {
		t.Errorf("expected dependency id t2 in body; got: %s", gotBody)
	}
}

func TestTasksCreateWithMultipleDependsOn(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t99","attributes":{"project_id":"proj1","kind":"feature","title":"Multi Dep Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Multi Dep Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("depends-on", "t2")
	_ = cmd.Flags().Set("depends-on", "t3")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create with multiple depends-on failed: %v", err)
	}
	if !strings.Contains(gotBody, `"t2"`) {
		t.Errorf("expected dependency id t2 in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, `"t3"`) {
		t.Errorf("expected dependency id t3 in body; got: %s", gotBody)
	}
}

func TestTasksCreateNoDependsOnOmitted(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t99","attributes":{"project_id":"proj1","kind":"feature","title":"No Dep Task","stage":"planning","status":"open"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "No Dep Task")
	_ = cmd.Flags().Set("description", "Details")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create without depends-on failed: %v", err)
	}
	if strings.Contains(gotBody, `"depends_on"`) {
		t.Errorf("expected no depends_on in body when flag not set; got: %s", gotBody)
	}
}

func TestTasksUnblock(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing/wrong auth: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"1","attributes":{"status":"open","stage":"implementing"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := unblockCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("unblock failed: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("expected POST; got %s", gotMethod)
	}
	if gotPath != "/api/tasks/t1/unblock" {
		t.Errorf("expected /api/tasks/t1/unblock; got %s", gotPath)
	}
	if len(gotBody) != 0 {
		t.Errorf("expected no request body; got: %s", gotBody)
	}
	if !strings.Contains(out.String(), "t1") {
		t.Errorf("output missing task id:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "unblocked") {
		t.Errorf("output missing 'unblocked':\n%s", out.String())
	}
}

func TestTasksUnblockJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"1","attributes":{"status":"open","stage":"implementing"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := unblockCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("unblock JSON failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"id"`) {
		t.Errorf("expected 'id' field in JSON output:\n%s", got)
	}
	if !strings.Contains(got, `"t1"`) {
		t.Errorf("expected task id in JSON output:\n%s", got)
	}
}

func TestTasksUnblockError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusConflict)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"409","detail":"task is not blocked"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := unblockCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error for 409 response")
	}
	if !strings.Contains(err.Error(), "task is not blocked") {
		t.Errorf("expected server error message; got: %v", err)
	}
}

func TestTasksUnblockDryRun(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	renderer := output.New(false, "", &out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})

	cmd := unblockCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("unblock dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	if !strings.Contains(out.String(), "dry-run") {
		t.Errorf("expected dry-run message; got: %s", out.String())
	}
}

func TestTasksApprove(t *testing.T) {
	const response = `{"data":{"type":"tasks","id":"server-id","attributes":{"status":"implementing","stage":"review","awaiting_human_gate":false,"awaiting_human_gate_stage":null}}}`
	const path = "/api/tasks/team%2Ftask/gate_approval"
	for _, tc := range []struct {
		name     string
		status   int
		detail   string
		jsonMode bool
		dryRun   bool
	}{
		{name: "confirmation", status: http.StatusOK},
		{name: "JSON", status: http.StatusOK, jsonMode: true},
		{name: "unauthorized", status: http.StatusUnauthorized},
		{name: "forbidden", status: http.StatusForbidden, detail: "Human gate approval requires a user."},
		{name: "not found", status: http.StatusNotFound, detail: "Task not found."},
		{name: "no pending gate", status: http.StatusConflict, detail: "The task is not awaiting human approval at the implementing stage."},
		{name: "already approved", status: http.StatusConflict, detail: "The task is not awaiting human approval at the pending stage."},
		{name: "dry run", dryRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if tc.dryRun {
					t.Error("dry-run sent a request")
					return
				}
				if r.Method != http.MethodPost || r.URL.RequestURI() != path {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || len(body) != 0 || r.Header.Get("Authorization") != "Bearer test-token" ||
					r.Header.Get("Accept") != "application/vnd.api+json" || r.Header.Get("Content-Type") != "" {
					t.Errorf("expected authenticated bodyless JSON:API request, got body %q, headers %v, error %v", body, r.Header, err)
				}
				if tc.status != http.StatusUnauthorized {
					w.Header().Set("Content-Type", "application/vnd.api+json")
				}
				w.WriteHeader(tc.status)
				switch {
				case tc.status == http.StatusOK:
					_, _ = fmt.Fprint(w, response)
				case tc.detail != "":
					_, _ = fmt.Fprintf(w, `{"errors":[{"status":"%d","detail":%q}]}`, tc.status, tc.detail)
				}
			}))
			defer ts.Close()

			var out bytes.Buffer
			ctx := makeCtx(t, ts.URL, "test-token", tc.jsonMode, &out)
			if tc.dryRun {
				ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})
			}
			cmd := approveCmd()
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			cmd.SetContext(ctx)
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"team/task"})
			err := cmd.Execute()

			wantRequests := int32(1)
			if tc.dryRun {
				wantRequests = 0
			}
			if got := requests.Load(); got != wantRequests {
				t.Errorf("got %d requests, want %d", got, wantRequests)
			}
			switch {
			case tc.status >= 400:
				detail := tc.detail
				if detail == "" {
					detail = "Unauthorized"
				}
				if err == nil || !strings.Contains(err.Error(), detail) || out.Len() != 0 {
					t.Fatalf("want error %q and no output, got %v and %q", detail, err, &out)
				}
			case err != nil:
				t.Fatal(err)
			case tc.jsonMode:
				var result struct {
					ID         string         `json:"id"`
					Type       string         `json:"type"`
					Attributes map[string]any `json:"attributes"`
				}
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				stage, hasGateStage := result.Attributes["awaiting_human_gate_stage"]
				if result.ID != "server-id" || result.Type != "tasks" ||
					result.Attributes["status"] != "implementing" || result.Attributes["stage"] != "review" ||
					result.Attributes["awaiting_human_gate"] != false || !hasGateStage || stage != nil {
					t.Fatalf("unexpected task resource: %s", &out)
				}
			default:
				want := "task team/task approved\n"
				if tc.dryRun {
					want = "dry-run: would POST " + path + "\n"
				}
				if out.String() != want {
					t.Errorf("stdout = %q, want %q", &out, want)
				}
			}
		})
	}
}

func TestTasksListGlobal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tasks" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("expected no query parameters for global list; got: %s", r.URL.RawQuery)
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing/wrong auth: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t1","attributes":{"project_id":"proj1","kind":"feature","title":"Global Task","stage":"planning","status":"open"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	// no --project-id flag set

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("global list failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "Global Task") {
		t.Errorf("output missing task title:\n%s", got)
	}
	if !strings.Contains(got, "t1") {
		t.Errorf("output missing task id:\n%s", got)
	}
}

func TestTasksListOptionalProjectIDFilter(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "project_id=proj42" {
			t.Errorf("expected project_id=proj42 query; got: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t2","attributes":{"project_id":"proj42","kind":"bug","title":"Filtered Task","stage":"implementing","status":"open"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj42")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("filtered list failed: %v", err)
	}
	if !strings.Contains(out.String(), "Filtered Task") {
		t.Errorf("output missing filtered task title:\n%s", out.String())
	}
}

func TestTasksListFullIndexFields(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"tasks","id":"t1","attributes":{`+
			`"title":"T","kind":"feature","stage":"planning","status":"open",`+
			`"current_state":"idle","pr_url":"https://github.com/org/repo/pull/5",`+
			`"pr_merged_at":"2026-01-10T12:00:00Z","merge_commit_sha":"abc123",`+
			`"ci_status":"success","ci_status_url":"https://ci.example.com/1",`+
			`"blocked_reason":"",`+
			`"completed_at":"","picked_up_at":"2026-01-09T08:00:00Z",`+
			`"prompt_hash":"deadbeef","updated_at":"2026-01-10T12:01:00Z",`+
			`"created_at":"2026-01-08T00:00:00Z"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list full fields failed: %v", err)
	}
	got := out.String()
	for _, field := range []string{
		`"pr_url"`, `"ci_status"`, `"updated_at"`, `"prompt_hash"`,
		`"current_state"`, `"picked_up_at"`, `"merge_commit_sha"`,
		`"ci_status_url"`, `"pr_merged_at"`,
	} {
		if !strings.Contains(got, field) {
			t.Errorf("JSON output missing field %s:\n%s", field, got)
		}
	}
	if !strings.Contains(got, "deadbeef") {
		t.Errorf("expected prompt_hash value in output:\n%s", got)
	}
	if !strings.Contains(got, "https://github.com/org/repo/pull/5") {
		t.Errorf("expected pr_url value in output:\n%s", got)
	}
}

func TestTasksUpdateSetDependsOn(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("unexpected method: %s", r.Method)
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("depends-on", "id1")
	_ = cmd.Flags().Set("depends-on", "id2")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update set depends-on failed: %v", err)
	}
	if !strings.Contains(gotBody, `"depends_on"`) {
		t.Errorf("expected depends_on in body; got: %s", gotBody)
	}
	if !strings.Contains(gotBody, `"id1"`) || !strings.Contains(gotBody, `"id2"`) {
		t.Errorf("expected id1 and id2 in body; got: %s", gotBody)
	}
}

func TestTasksUpdateClearDependsOn(t *testing.T) {
	var gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("clear-depends-on", "true")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update clear depends-on failed: %v", err)
	}
	if !strings.Contains(gotBody, `"depends_on":[]`) {
		t.Errorf("expected depends_on:[] in body; got: %s", gotBody)
	}
}

func TestTasksUpdateRemoveOneDependsOn(t *testing.T) {
	var reqCount int32
	var gotPatchBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqCount, 1)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case n == 1 && r.Method == http.MethodGet:
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"depends_on":["id1","id2"]}}}`)
		default:
			b, _ := io.ReadAll(r.Body)
			gotPatchBody = string(b)
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{}}}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("remove-depends-on", "id2")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update remove one depends-on failed: %v", err)
	}
	if !strings.Contains(gotPatchBody, `"id1"`) {
		t.Errorf("expected id1 to remain in body; got: %s", gotPatchBody)
	}
	if strings.Contains(gotPatchBody, `"id2"`) {
		t.Errorf("expected id2 to be removed from body; got: %s", gotPatchBody)
	}
}

func TestTasksUpdateRemoveSeveralDependsOn(t *testing.T) {
	var reqCount int32
	var gotPatchBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqCount, 1)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case n == 1 && r.Method == http.MethodGet:
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{"depends_on":["id1","id2","id3"]}}}`)
		default:
			b, _ := io.ReadAll(r.Body)
			gotPatchBody = string(b)
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t1","attributes":{}}}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("remove-depends-on", "id1")
	_ = cmd.Flags().Set("remove-depends-on", "id2")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update remove several depends-on failed: %v", err)
	}
	if !strings.Contains(gotPatchBody, `"id3"`) {
		t.Errorf("expected id3 to remain in body; got: %s", gotPatchBody)
	}
	if strings.Contains(gotPatchBody, `"id1"`) || strings.Contains(gotPatchBody, `"id2"`) {
		t.Errorf("expected id1 and id2 to be removed; got: %s", gotPatchBody)
	}
}

func TestTasksUpdateConflictingFlags(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("depends-on", "id1")
	_ = cmd.Flags().Set("clear-depends-on", "true")

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error for conflicting flags")
	}
	if called {
		t.Error("conflicting flags should not make HTTP request")
	}
	if !strings.Contains(err.Error(), "cannot be combined") {
		t.Errorf("expected conflict message; got: %v", err)
	}
}

func TestTasksUpdateConflictingFlagsRemoveAndClear(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("remove-depends-on", "id1")
	_ = cmd.Flags().Set("clear-depends-on", "true")

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error for conflicting remove and clear flags")
	}
	if called {
		t.Error("conflicting flags should not make HTTP request")
	}
	if !strings.Contains(err.Error(), "cannot be combined") {
		t.Errorf("expected conflict message; got: %v", err)
	}
}

func TestTasksUpdate422DependsOnError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"detail":"Dependency cycle detected"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("depends-on", "id1")

	err := cmd.RunE(cmd, []string{"t1"})
	if err == nil {
		t.Fatal("expected error for 422 response")
	}
	if !strings.Contains(err.Error(), "Dependency cycle detected") {
		t.Errorf("expected cycle error message; got: %v", err)
	}
}

func TestTasksUpdateDryRun(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer ts.Close()

	var out bytes.Buffer
	renderer := output.New(false, "", &out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("depends-on", "id1")

	if err := cmd.RunE(cmd, []string{"t1"}); err != nil {
		t.Fatalf("update dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	if !strings.Contains(out.String(), "dry-run") {
		t.Errorf("expected dry-run message; got: %s", out.String())
	}
}

func TestTasksCreateWatch_Timeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"project_id":"proj1","kind":"feature","title":"Watch Task","stage":"planning","status":"open"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew":
			_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"tnew","attributes":{"stage":"planning","pr_number":0}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/tasks/tnew/activities":
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("project-id", "proj1")
	_ = cmd.Flags().Set("kind", "feature")
	_ = cmd.Flags().Set("title", "Watch Task")
	_ = cmd.Flags().Set("description", "Details")
	_ = cmd.Flags().Set("watch", "true")
	_ = cmd.Flags().Set("interval", "10s")
	_ = cmd.Flags().Set("timeout", "50ms")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected non-nil error for timeout")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected 'timed out' in error; got: %v", err)
	}
}

func TestTasksGet_BillableMinutes_Running(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t10","attributes":{"kind":"feature","title":"Running Task","stage":"implementing","status":"open","billable_compute_minutes":5,"billable_compute_minutes_final":false}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t10"}); err != nil {
		t.Fatalf("get running failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "5") {
		t.Errorf("output missing billable_compute_minutes value 5:\n%s", got)
	}
	if !strings.Contains(got, "false") {
		t.Errorf("output missing billable_compute_minutes_final=false:\n%s", got)
	}
}

func TestTasksGet_BillableMinutes_Terminal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t11","attributes":{"kind":"feature","title":"Terminal Task","stage":"completed","status":"open","billable_compute_minutes":12,"billable_compute_minutes_final":true}}}`)
	}))
	defer ts.Close()

	t.Run("text", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", false, &out)

		cmd := getCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, []string{"t11"}); err != nil {
			t.Fatalf("get terminal text failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "12") {
			t.Errorf("output missing billable_compute_minutes value 12:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("output missing billable_compute_minutes_final=true:\n%s", got)
		}
	})

	t.Run("json", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", true, &out)

		cmd := getCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, []string{"t11"}); err != nil {
			t.Fatalf("get terminal json failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, `"billable_compute_minutes"`) {
			t.Errorf("JSON output missing billable_compute_minutes key:\n%s", got)
		}
		if !strings.Contains(got, `"billable_compute_minutes_final"`) {
			t.Errorf("JSON output missing billable_compute_minutes_final key:\n%s", got)
		}
		if !strings.Contains(got, "12") {
			t.Errorf("JSON output missing value 12:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("JSON output missing true:\n%s", got)
		}
	})
}

func TestTasksGet_BillableMinutes_Zero(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t12","attributes":{"kind":"feature","title":"Zero Task","stage":"planning","status":"open","billable_compute_minutes":0,"billable_compute_minutes_final":false}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t12"}); err != nil {
		t.Fatalf("get zero minutes failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "0") {
		t.Errorf("output missing billable_compute_minutes value 0:\n%s", got)
	}
	if !strings.Contains(got, "false") {
		t.Errorf("output missing billable_compute_minutes_final=false:\n%s", got)
	}
}

func TestTasksList_BillableMinutes(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[`+
			`{"type":"tasks","id":"t1","attributes":{"kind":"feature","title":"Task One","stage":"implementing","status":"open","billable_compute_minutes":3,"billable_compute_minutes_final":false}},`+
			`{"type":"tasks","id":"t2","attributes":{"kind":"bug","title":"Task Two","stage":"completed","status":"open","billable_compute_minutes":8,"billable_compute_minutes_final":true}}`+
			`]}`)
	}))
	defer ts.Close()

	t.Run("text", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", false, &out)

		cmd := listCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, nil); err != nil {
			t.Fatalf("list text failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "3") {
			t.Errorf("output missing value 3:\n%s", got)
		}
		if !strings.Contains(got, "8") {
			t.Errorf("output missing value 8:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("output missing true for final=true:\n%s", got)
		}
	})

	t.Run("json", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", true, &out)

		cmd := listCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, nil); err != nil {
			t.Fatalf("list json failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, `"billable_compute_minutes"`) {
			t.Errorf("JSON output missing billable_compute_minutes key:\n%s", got)
		}
		if !strings.Contains(got, `"billable_compute_minutes_final"`) {
			t.Errorf("JSON output missing billable_compute_minutes_final key:\n%s", got)
		}
	})
}

func TestTasksGet_ComputeCost_Running(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t20","attributes":{"kind":"feature","title":"Running Task","stage":"implementing","status":"open","billable_compute_minutes":0,"billable_compute_minutes_final":false,"compute_cost":{"amount_cents":250,"currency":"usd","final":false}}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"t20"}); err != nil {
		t.Fatalf("get running compute_cost failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "250") {
		t.Errorf("output missing compute_cost amount_cents 250:\n%s", got)
	}
	if !strings.Contains(got, "usd") {
		t.Errorf("output missing compute_cost currency usd:\n%s", got)
	}
	if !strings.Contains(got, "false") {
		t.Errorf("output missing compute_cost final=false:\n%s", got)
	}
}

func TestTasksGet_ComputeCost_Terminal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t21","attributes":{"kind":"feature","title":"Terminal Task","stage":"completed","status":"open","billable_compute_minutes":90,"billable_compute_minutes_final":true,"compute_cost":{"amount_cents":9000,"currency":"usd","final":true}}}}`)
	}))
	defer ts.Close()

	t.Run("text", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", false, &out)

		cmd := getCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, []string{"t21"}); err != nil {
			t.Fatalf("get terminal compute_cost text failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "9000") {
			t.Errorf("output missing compute_cost amount_cents 9000:\n%s", got)
		}
		if !strings.Contains(got, "usd") {
			t.Errorf("output missing compute_cost currency usd:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("output missing compute_cost final=true:\n%s", got)
		}
	})

	t.Run("json", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", true, &out)

		cmd := getCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, []string{"t21"}); err != nil {
			t.Fatalf("get terminal compute_cost json failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, `"compute_cost"`) {
			t.Errorf("JSON output missing compute_cost key:\n%s", got)
		}
		if !strings.Contains(got, `"amount_cents"`) {
			t.Errorf("JSON output missing amount_cents key:\n%s", got)
		}
		if !strings.Contains(got, `"currency"`) {
			t.Errorf("JSON output missing currency key:\n%s", got)
		}
		if !strings.Contains(got, `"final"`) {
			t.Errorf("JSON output missing final key:\n%s", got)
		}
		if !strings.Contains(got, "9000") {
			t.Errorf("JSON output missing value 9000:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("JSON output missing true:\n%s", got)
		}
	})
}

func TestTasksList_ComputeCost(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[`+
			`{"type":"tasks","id":"t30","attributes":{"kind":"feature","title":"Task Running","stage":"implementing","status":"open","billable_compute_minutes":0,"billable_compute_minutes_final":false,"compute_cost":{"amount_cents":250,"currency":"usd","final":false}}},`+
			`{"type":"tasks","id":"t31","attributes":{"kind":"bug","title":"Task Done","stage":"completed","status":"open","billable_compute_minutes":90,"billable_compute_minutes_final":true,"compute_cost":{"amount_cents":9000,"currency":"usd","final":true}}}`+
			`]}`)
	}))
	defer ts.Close()

	t.Run("text", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", false, &out)

		cmd := listCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, nil); err != nil {
			t.Fatalf("list compute_cost text failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "250") {
			t.Errorf("output missing compute_cost amount_cents 250:\n%s", got)
		}
		if !strings.Contains(got, "9000") {
			t.Errorf("output missing compute_cost amount_cents 9000:\n%s", got)
		}
		if !strings.Contains(got, "false") {
			t.Errorf("output missing compute_cost final=false:\n%s", got)
		}
		if !strings.Contains(got, "true") {
			t.Errorf("output missing compute_cost final=true:\n%s", got)
		}
	})

	t.Run("json", func(t *testing.T) {
		var out bytes.Buffer
		ctx := makeCtx(t, ts.URL, "tok", true, &out)

		cmd := listCmd()
		cmd.SetContext(ctx)
		cmd.SetOut(&out)

		if err := cmd.RunE(cmd, nil); err != nil {
			t.Fatalf("list compute_cost json failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, `"compute_cost"`) {
			t.Errorf("JSON output missing compute_cost key:\n%s", got)
		}
		if !strings.Contains(got, `"amount_cents"`) {
			t.Errorf("JSON output missing amount_cents key:\n%s", got)
		}
		if !strings.Contains(got, `"currency"`) {
			t.Errorf("JSON output missing currency key:\n%s", got)
		}
		if !strings.Contains(got, `"final"`) {
			t.Errorf("JSON output missing final key:\n%s", got)
		}
	})
}

func runTasksGetCIFailedCheck(t *testing.T, attrs string, jsonMode bool) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"tasks","id":"t30","attributes":{"kind":"feature","title":"CI Task","stage":"implementing","status":"open","ci_status":"failure",`+attrs+`}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", jsonMode, &out)
	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, []string{"t30"}); err != nil {
		t.Fatalf("get failed: %v", err)
	}
	return out.String()
}

func TestTasksGet_CIFailedCheck_Set(t *testing.T) {
	got := runTasksGetCIFailedCheck(t, `"ci_failed_check":"build-and-test"`, false)
	if !strings.Contains(got, "CI_FAILED_CHECK") || !strings.Contains(got, "build-and-test") {
		t.Errorf("table missing failed check:\n%s", got)
	}
	gotJSON := runTasksGetCIFailedCheck(t, `"ci_failed_check":"build-and-test"`, true)
	if !strings.Contains(gotJSON, `"ci_failed_check": "build-and-test"`) && !strings.Contains(gotJSON, `"ci_failed_check":"build-and-test"`) {
		t.Errorf("JSON missing failed check value:\n%s", gotJSON)
	}
}

func TestTasksGet_CIFailedCheck_Null(t *testing.T) {
	got := runTasksGetCIFailedCheck(t, `"ci_failed_check":null`, false)
	if strings.Contains(got, "build-and-test") || strings.Contains(got, "null") {
		t.Errorf("table must show no failed check:\n%s", got)
	}
	gotJSON := runTasksGetCIFailedCheck(t, `"ci_failed_check":null`, true)
	if !strings.Contains(gotJSON, `"ci_failed_check": null`) && !strings.Contains(gotJSON, `"ci_failed_check":null`) {
		t.Errorf("JSON must carry null:\n%s", gotJSON)
	}
}
