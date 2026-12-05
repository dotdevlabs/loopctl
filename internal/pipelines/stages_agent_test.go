package pipelines

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

func TestStagesAdd_AgentID(t *testing.T) {
	var patchBody []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.Method == http.MethodPatch {
			patchBody, _ = io.ReadAll(r.Body)
		}
		_, _ = fmt.Fprint(w, pipelineNoStagesResponse("p1", "x"))
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := stagesAddCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "s")
	_ = cmd.Flags().Set("agent-id", "7")
	if err := cmd.RunE(cmd, []string{"p1"}); err != nil {
		t.Fatalf("stages add --agent-id failed: %v", err)
	}
	var body struct {
		Pipeline struct {
			Stages []map[string]any `json:"stages"`
		} `json:"pipeline"`
	}
	if err := json.Unmarshal(patchBody, &body); err != nil || len(body.Pipeline.Stages) != 1 {
		t.Fatalf("bad body %s: %v", patchBody, err)
	}
	if got := body.Pipeline.Stages[0]["agent_id"]; got != float64(7) {
		t.Errorf("agent_id = %v, want 7", got)
	}
}

func TestStagesAdd_AgentIDError422(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"agent is not available"}]}`)
			return
		}
		_, _ = fmt.Fprint(w, pipelineNoStagesResponse("p1", "x"))
	}))
	defer ts.Close()

	cmd := stagesAddCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("name", "s")
	_ = cmd.Flags().Set("agent-id", "99")
	if err := cmd.RunE(cmd, []string{"p1"}); err == nil || !strings.Contains(err.Error(), "agent is not available") {
		t.Errorf("want 422 message, got %v", err)
	}
}

func TestStagesUpdate_AgentIDRequestAndOutput(t *testing.T) {
	var gotBody []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, stageResourceResponse("s1", map[string]any{
			"role": "implementing", "stage_type": "ai", "gate": "automated", "position": 1, "agent_id": "7",
		}))
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := stagesUpdateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("agent-id", "7")
	if err := cmd.RunE(cmd, []string{"p1", "s1"}); err != nil {
		t.Fatalf("stages update --agent-id failed: %v", err)
	}
	if string(gotBody) != `{"pipeline_stage":{"agent_id":7}}` {
		t.Errorf("body = %s", gotBody)
	}
	if !strings.Contains(out.String(), "AGENT") || !strings.Contains(out.String(), "7") {
		t.Errorf("output missing agent: %s", out.String())
	}

	out.Reset()
	cmd = stagesUpdateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", true, &out))
	_ = cmd.Flags().Set("agent-id", "7")
	if err := cmd.RunE(cmd, []string{"p1", "s1"}); err != nil || !strings.Contains(out.String(), `"agent_id": "7"`) {
		t.Errorf("json output: %v\n%s", err, out.String())
	}
}

func TestStagesUpdate_AgentIDError422(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"agent is not available"}]}`)
	}))
	defer ts.Close()

	cmd := stagesUpdateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("agent-id", "99")
	if err := cmd.RunE(cmd, []string{"p1", "s1"}); err == nil || !strings.Contains(err.Error(), "agent is not available") {
		t.Errorf("want 422 message, got %v", err)
	}
}

func TestConformance_StagesUpdateAgentID(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	var violations []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		violations = schema.CheckRequest(r, endpoints)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, stageResourceResponse("s1", map[string]any{"role": "x", "stage_type": "ai", "gate": "automated", "position": 1}))
	}))
	defer ts.Close()

	cmd := stagesUpdateCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
	_ = cmd.Flags().Set("agent-id", "7")
	if err := cmd.RunE(cmd, []string{"p1", "s1"}); err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Errorf("conformance violations: %v", violations)
	}
}
