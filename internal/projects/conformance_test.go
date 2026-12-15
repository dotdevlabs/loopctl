package projects

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dotdevlabs/loopctl/internal/schema"
)

func loadSchemaOrSkip(t *testing.T) []schema.EndpointAttrs {
	t.Helper()
	endpoints, err := schema.Load()
	if err != nil {
		t.Skipf("cannot load schema fixture: %v", err)
	}
	return endpoints
}

func TestConformance_ProjectsList(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	var violations []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		violations = schema.CheckRequest(r, endpoints)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[]}`)
	}))
	defer ts.Close()

	ctx := makeCtx(t, ts.URL, "tok", false, io.Discard)
	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(io.Discard)
	_ = cmd.RunE(cmd, nil)

	if len(violations) != 0 {
		t.Errorf("conformance violations for projects list: %v", violations)
	}
}

func TestConformance_ProjectsGet(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	var violations []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		violations = schema.CheckRequest(r, endpoints)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"p1","attributes":{}}}`)
	}))
	defer ts.Close()

	ctx := makeCtx(t, ts.URL, "tok", false, io.Discard)
	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(io.Discard)
	_ = cmd.RunE(cmd, []string{"p1"})

	if len(violations) != 0 {
		t.Errorf("conformance violations for projects get: %v", violations)
	}
}

func TestConformance_ProjectsCreate(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	for _, args := range [][]string{
		{"--repo", "acme/new", "--public"},
		{"--repo", "acme/existing", "--slug", "existing", "--pipeline-id", "5", "--default-agent-id", "21"},
	} {
		t.Run(args[1], func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if violations := schema.CheckRequest(r, endpoints); len(violations) != 0 {
					t.Errorf("projects create: %v", violations)
				}
				w.Header().Set("Content-Type", "application/vnd.api+json")
				w.WriteHeader(http.StatusCreated)
				_, _ = fmt.Fprint(w, projectWithAgents)
			}))
			defer ts.Close()
			cmd := createCmd()
			cmd.SetArgs(append(args, "--name", "MyProject", "--platform-id", "1"))
			if err := cmd.ExecuteContext(makeCtx(t, ts.URL, "tok", false, io.Discard)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConformance_ProjectsUpdate(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	var violations []string
	var gotContentType string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		violations = schema.CheckRequest(r, endpoints)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"repository_state":"pending","repository_failure_reason":null}}}`)
	}))
	defer ts.Close()

	ctx := makeCtx(t, ts.URL, "tok", false, io.Discard)
	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(io.Discard)
	_ = cmd.Flags().Set("pipeline-id", "9")
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatal(err)
	}

	if len(violations) != 0 {
		t.Errorf("conformance violations for projects update: %v", violations)
	}
	if gotContentType != "application/json" {
		t.Errorf("projects update Content-Type = %q; want application/json", gotContentType)
	}
}

func TestConformance_ProjectsCreateMissingRepo(t *testing.T) {
	endpoints := loadSchemaOrSkip(t)
	body := `{"project":{"git_repo_url":"https://github.com/acme/daybreak","platform_id":1}}`
	req, _ := http.NewRequest(http.MethodPost, "/api/projects", strings.NewReader(body))
	violations := strings.Join(schema.CheckRequest(req, endpoints), "\n")
	for _, want := range []string{`required field "repo" missing`, `field "git_repo_url" not in schema`} {
		if !strings.Contains(violations, want) {
			t.Errorf("missing %q in %s", want, violations)
		}
	}
}

func TestConformance_ProjectsListPaginates(t *testing.T) {
	var requestCount int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requestCount, 1)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.URL.RawQuery == "" {
			_, _ = fmt.Fprintf(w,
				`{"data":[{"type":"projects","id":"p1","attributes":{"name":"Alpha","platform_id":"pf1","git_repo_url":""}}],"links":{"next":"%s/api/projects?page%%5Bnumber%%5D=2"}}`,
				"http://"+r.Host)
		} else {
			_, _ = fmt.Fprint(w,
				`{"data":[{"type":"projects","id":"p2","attributes":{"name":"Beta","platform_id":"pf1","git_repo_url":""}}],"links":{}}`)
		}
	}))
	defer ts.Close()

	var out strings.Builder
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("projects list with pagination failed: %v", err)
	}
	if got := atomic.LoadInt32(&requestCount); got != 2 {
		t.Errorf("expected 2 requests (2 pages); got %d", got)
	}
	result := out.String()
	if !strings.Contains(result, "Alpha") {
		t.Errorf("output missing Alpha from page 1:\n%s", result)
	}
	if !strings.Contains(result, "Beta") {
		t.Errorf("output missing Beta from page 2:\n%s", result)
	}
}
