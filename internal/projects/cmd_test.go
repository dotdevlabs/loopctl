package projects

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/dotdevlabs/ctlkit/pkg/airef"
	"github.com/dotdevlabs/ctlkit/pkg/clierror"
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

func TestProjectsRepositoryOutput(t *testing.T) {
	for _, args := range [][]string{
		{"list"}, {"get", "1"},
		{"create", "--name", "Alpha", "--platform-id", "3", "--repo", "acme/alpha"},
		{"update", "1", "--display-name", "Alpha"},
	} {
		for _, tc := range []struct{ state, reason string }{
			{"failed", "Permission denied"}, {"pending", ""}, {"created", ""}, {"", ""},
		} {
			t.Run(args[0]+"/"+tc.state, func(t *testing.T) {
				attrs := map[string]any{"name": "Alpha", "repository_state": nil, "repository_failure_reason": nil}
				if tc.state != "" {
					attrs["repository_state"] = tc.state
				}
				if tc.reason != "" {
					attrs["repository_failure_reason"] = tc.reason
				}
				var data any = map[string]any{"id": "1", "type": "projects", "attributes": attrs}
				if args[0] == "list" {
					data = []any{data}
				}
				ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/vnd.api+json")
					json.NewEncoder(w).Encode(map[string]any{"data": data})
				}))
				defer ts.Close()
				for _, jsonMode := range []bool{false, true} {
					var out bytes.Buffer
					cmd := NewCmd()
					cmd.SetArgs(args)
					if err := cmd.ExecuteContext(makeCtx(t, ts.URL, "tok", jsonMode, &out)); err != nil {
						t.Fatal(err)
					}
					if jsonMode {
						var got map[string]any
						if err := json.Unmarshal(out.Bytes(), &got); err != nil {
							t.Fatal(err)
						}
						resource := got
						if args[0] == "list" {
							resource = got["data"].([]any)[0].(map[string]any)
						}
						actual := resource["attributes"].(map[string]any)
						for key, want := range attrs {
							if v, ok := actual[key]; !ok || v != want {
								t.Errorf("expected %s=%v in %s", key, want, out.String())
							}
						}
						continue
					}
					got := strings.Join(strings.Fields(out.String()), " ")
					want := strings.TrimSpace("1 Alpha " + tc.state + " " + tc.reason)
					if !strings.Contains(got, "REPO_STATE REPO_FAILURE_REASON") || !strings.Contains(got, want) || strings.Contains(got, "null") {
						t.Errorf("expected repository columns and %q, got %s", want, got)
					}
				}
			})
		}
	}
}

func TestProjectsList(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing/wrong auth header: %s", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Accept") != "application/vnd.api+json" {
			t.Errorf("expected JSON:API Accept header; got: %s", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"projects","id":"p1","attributes":{"name":"Alpha","platform_id":"pf1","git_repo_url":"https://github.com/a/b"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "Alpha") {
		t.Errorf("output missing project name:\n%s", got)
	}
	if !strings.Contains(got, "p1") {
		t.Errorf("output missing project id:\n%s", got)
	}
}

func TestProjectsListJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"projects","id":"p1","attributes":{"name":"Alpha","platform_id":"pf1"}}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list json failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"data"`) {
		t.Errorf("expected JSON collection envelope; got:\n%s", got)
	}
	if !strings.Contains(got, "Alpha") {
		t.Errorf("expected project name in JSON; got:\n%s", got)
	}
}

func TestProjectsGet(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects/p1" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"p1","attributes":{"name":"Alpha","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, []string{"p1"}); err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if !strings.Contains(out.String(), "Alpha") {
		t.Errorf("output missing project name:\n%s", out.String())
	}
}

func TestProjectsGet404(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"404","detail":"not found"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := getCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"nonexistent"})
	if err == nil {
		t.Fatal("expected error for 404")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not-found message; got: %v", err)
	}
}

func TestProjectsRepositoryHelp(t *testing.T) {
	for _, verb := range []string{"create", "update"} {
		var out bytes.Buffer
		cmd := NewCmd()
		cmd.SetOut(&out)
		cmd.SetArgs([]string{verb, "--help"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"background after projects create returns", "projects get <id>", "pending, created or failed", "REPO_FAILURE_REASON", "projects update <id> --repo org/name"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s help missing %q", verb, want)
			}
		}
	}
}

func TestProjectsCreateHelpAndAI(t *testing.T) {
	cmd := createCmd()
	var help bytes.Buffer
	cmd.SetOut(&help)
	if err := cmd.Help(); err != nil {
		t.Fatal(err)
	}
	var reference []byte
	for _, sub := range airef.Build(NewCmd(), "loopctl", "test", nil).Commands {
		if sub.Use == "create" {
			var err error
			reference, err = json.Marshal(sub)
			if err != nil {
				t.Fatal(err)
			}
			for _, flag := range sub.Flags {
				if flag.Name == "repo" && !flag.Required {
					t.Error("ai must mark repo required")
				}
			}
		}
	}
	for _, doc := range []string{help.String(), string(reference)} {
		for _, want := range []string{"--repo org/name", "links an existing repository", "private unless", "--public", "--repo acme/daybreak", "--repo acme/storefront"} {
			if !strings.Contains(doc, want) {
				t.Errorf("missing %q in %s", want, doc)
			}
		}
	}
}

func TestProjectsCreateRequest(t *testing.T) {
	for _, tc := range []struct {
		repo  string
		flags []string
		want  string
	}{
		{"acme/daybreak", nil, `{"project":{"display_name":"Daybreak","repo":"acme/daybreak","platform_id":"3"}}`},
		{"acme/new", []string{"--public", "--pipeline-id", "4", "--default-agent-id", "21"},
			`{"new_repo_private":false,"project":{"display_name":"Daybreak","repo":"acme/new","platform_id":"3","pipeline_id":"4","default_agent_id":21}}`},
		{"Org-2/Existing_v1.0", []string{"--slug", "custom", "--pipeline-id", "4", "--default-agent-id", "21"},
			`{"project":{"name":"custom","display_name":"Daybreak","repo":"Org-2/Existing_v1.0","platform_id":"3","pipeline_id":"4","default_agent_id":21}}`},
	} {
		t.Run(tc.repo, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.RequestURI() != "/api/projects" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected request: %s %s %s", r.Method, r.URL, r.Header.Get("Content-Type"))
				}
				var got, want map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal([]byte(tc.want), &want); err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("got %v, want %s", got, tc.want)
				}
				w.Header().Set("Content-Type", "application/vnd.api+json")
				w.WriteHeader(http.StatusCreated)
				_, _ = fmt.Fprint(w, projectWithAgents)
			}))
			defer ts.Close()
			cmd := createCmd()
			cmd.SetArgs(append([]string{"--name", "Daybreak", "--platform-id", "3", "--repo", tc.repo}, tc.flags...))
			if err := cmd.ExecuteContext(makeCtx(t, ts.URL, "tok", false, io.Discard)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProjectsCreateInvalidRepo(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid repo triggered HTTP request to %s", r.URL)
	}))
	defer ts.Close()
	for _, repo := range []string{"", "--repo", "https://github.com/a/b", "acme", "acme/a/b", "acme/.", "acme/..", "acme/ x", "-bad/name", "a_b/name", "acme/", "/name"} {
		cmd := createCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		args := []string{"--name", "Daybreak", "--platform", "rails", "--pipeline", "standard"}
		if repo == "--repo" {
			args = append(args, "--repo")
		} else if repo != "" {
			args = append(args, "--repo", repo)
		}
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(makeCtx(t, ts.URL, "tok", false, io.Discard))
		if e, ok := err.(*clierror.CLIError); !ok || e.Code != clierror.CodeUsage || !strings.Contains(e.Error(), "org/name") {
			t.Errorf("repo %q: expected org/name usage error, got %v", repo, err)
		}
	}
}

func TestProjectsCreateAPIError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"slug is taken"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyProj")
	_ = cmd.Flags().Set("platform-id", "pf1")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error on 422")
	}
	if !strings.Contains(err.Error(), "slug is taken") {
		t.Errorf("expected 'slug is taken' in error; got: %v", err)
	}
}

func TestProjectsCreate422Message(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"bad request"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyProj")
	_ = cmd.Flags().Set("platform-id", "pf1")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error on 422")
	}
	if !strings.Contains(err.Error(), "bad request") {
		t.Errorf("expected 'bad request' in error; got: %v", err)
	}
}

func TestProjectsCreateDryRun(t *testing.T) {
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
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: ts.URL, Token: "tok"})

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "DryProj")
	_ = cmd.Flags().Set("platform-id", "pf3")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	got := out.String()
	if !strings.Contains(got, "dry-run") {
		t.Errorf("expected dry-run message; got: %s", got)
	}
	if !strings.Contains(got, `"repo":"acme/daybreak"`) || strings.Contains(got, `"name":`) || strings.Contains(got, "new_repo_private") {
		t.Errorf("unexpected default dry-run body: %s", got)
	}
}

func TestProjectsCreateDryRunRepo(t *testing.T) {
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
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: ts.URL, Token: "tok"})

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "ExistingProj")
	_ = cmd.Flags().Set("platform-id", "pf3")
	_ = cmd.Flags().Set("public", "true")
	_ = cmd.Flags().Set("slug", "existing")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create dry-run repo failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	got := out.String()
	if !strings.Contains(got, `"new_repo_private":false`) || !strings.Contains(got, `"name":"existing"`) {
		t.Errorf("expected dry-run message; got: %s", got)
	}
}

func TestProjectsListVerbose(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":[{"type":"projects","id":"p1","attributes":{"name":"Alpha","platform_id":"pf1"}}]}`)
	}))
	defer ts.Close()

	var out, errBuf bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)
	ctx = apiclient.WithVerbose(ctx, &errBuf)

	cmd := listCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("list verbose failed: %v", err)
	}

	verbose := errBuf.String()
	if !strings.Contains(verbose, "GET") {
		t.Errorf("expected GET in verbose output; got: %q", verbose)
	}
	if !strings.Contains(verbose, "/api/projects") {
		t.Errorf("expected /api/projects in verbose output; got: %q", verbose)
	}
	if !strings.Contains(verbose, "200") {
		t.Errorf("expected status 200 in verbose output; got: %q", verbose)
	}
}

func TestProjectsCreateByPlatformName(t *testing.T) {
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/platforms":
			if r.Method != http.MethodGet {
				t.Errorf("unexpected method for platforms: %s", r.Method)
			}
			_, _ = fmt.Fprint(w, `{"data":[{"type":"platforms","id":"pf-rails","attributes":{"name":"rails","display_name":"Ruby on Rails"}}]}`)
		case "/api/projects":
			if r.Method != http.MethodPost {
				t.Errorf("unexpected method for projects: %s", r.Method)
			}
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &gotBody)
			_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"p200","attributes":{"name":"myapp","platform_id":"pf-rails"}}}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")
	_ = cmd.Flags().Set("platform", "rails")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create by platform name failed: %v", err)
	}

	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if proj["platform_id"] != "pf-rails" {
		t.Errorf("expected resolved platform_id=pf-rails; got: %v", proj["platform_id"])
	}
	if !strings.Contains(out.String(), "p200") {
		t.Errorf("expected created id in output; got: %s", out.String())
	}
}

func TestProjectsCreateByPlatformNameNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.URL.Path == "/api/platforms" {
			_, _ = fmt.Fprint(w, `{"data":[{"type":"platforms","id":"pf1","attributes":{"name":"rails","display_name":"Ruby on Rails"}}]}`)
			return
		}
		t.Errorf("unexpected path called: %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")
	_ = cmd.Flags().Set("platform", "django")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error for unknown platform name")
	}
	if !strings.Contains(err.Error(), "django") {
		t.Errorf("expected platform name in error; got: %v", err)
	}
}

func TestProjectsCreateByPipelineName(t *testing.T) {
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/platforms":
			_, _ = fmt.Fprint(w, `{"data":[{"type":"platforms","id":"pf1","attributes":{"name":"rails","display_name":"Ruby on Rails"}}]}`)
		case "/api/pipelines":
			if r.Method != http.MethodGet {
				t.Errorf("unexpected method for pipelines: %s", r.Method)
			}
			_, _ = fmt.Fprint(w, `{"data":[{"type":"pipelines","id":"pipe-auto","attributes":{"name":"Autonomous Feature","display_name":"Autonomous Feature"}}]}`)
		case "/api/projects":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &gotBody)
			_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"p300","attributes":{"name":"myapp","platform_id":"pf1"}}}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")
	_ = cmd.Flags().Set("platform", "rails")
	_ = cmd.Flags().Set("pipeline", "Autonomous Feature")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create by pipeline name failed: %v", err)
	}

	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if proj["pipeline_id"] != "pipe-auto" {
		t.Errorf("expected resolved pipeline_id=pipe-auto; got: %v", proj["pipeline_id"])
	}
}

func TestProjectsCreateByPipelineNameNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch r.URL.Path {
		case "/api/platforms":
			_, _ = fmt.Fprint(w, `{"data":[{"type":"platforms","id":"pf1","attributes":{"name":"rails","display_name":"Ruby on Rails"}}]}`)
		case "/api/pipelines":
			_, _ = fmt.Fprint(w, `{"data":[{"type":"pipelines","id":"pipe1","attributes":{"name":"autonomous-feature","display_name":"Autonomous Feature"}}]}`)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")
	_ = cmd.Flags().Set("platform", "rails")
	_ = cmd.Flags().Set("pipeline", "unknown-pipeline")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error for unknown pipeline name")
	}
	if !strings.Contains(err.Error(), "unknown-pipeline") {
		t.Errorf("expected pipeline name in error; got: %v", err)
	}
}

func TestProjectsCreateNoPlatformError(t *testing.T) {
	var out bytes.Buffer
	ctx := makeCtx(t, "http://localhost", "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error when no platform selector given")
	}
	if !strings.Contains(err.Error(), "--platform") {
		t.Errorf("expected --platform mention in error; got: %v", err)
	}
}

func TestProjectsCreateBothPlatformFlagsError(t *testing.T) {
	var out bytes.Buffer
	ctx := makeCtx(t, "http://localhost", "tok", false, &out)

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "MyApp")
	_ = cmd.Flags().Set("platform", "rails")
	_ = cmd.Flags().Set("platform-id", "pf1")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error when both --platform and --platform-id given")
	}
	if !strings.Contains(err.Error(), "--platform") {
		t.Errorf("expected --platform mention in error; got: %v", err)
	}
}

func TestProjectsUpdateRepo(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPatch || r.URL.RequestURI() != "/api/projects/1" ||
			strings.TrimSpace(string(body)) != `{"project":{"repo":"acme/daybreak"}}` {
			t.Errorf("unexpected request: %s %s %s (%v)", r.Method, r.URL, body, err)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		fmt.Fprint(w, `{"data":{"id":"1","type":"projects","attributes":{"repository_state":"pending"}}}`)
	}))
	defer ts.Close()
	var out bytes.Buffer
	cmd := updateCmd()
	cmd.SetArgs([]string{"1", "--repo", "acme/daybreak"})
	if err := cmd.ExecuteContext(makeCtx(t, ts.URL, "tok", false, &out)); err != nil || !strings.Contains(out.String(), "pending") {
		t.Fatalf("retry: %v, output %s", err, out.String())
	}
}

func TestProjectsUpdateRepoNoRequest(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to %s", r.URL)
	}))
	defer ts.Close()
	for _, dry := range []bool{false, true} {
		for _, repo := range []string{"", "acme", "acme/", "/x", "a/b/c", "acme/..", "acme/.", "acme/daybreak"} {
			if !dry && repo == "acme/daybreak" {
				continue
			}
			var out bytes.Buffer
			ctx := ctxutil.WithGlobalFlags(makeCtx(t, ts.URL, "tok", false, &out), ctxutil.GlobalFlags{DryRun: dry})
			cmd := updateCmd()
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{"1", "--repo", repo})
			err := cmd.ExecuteContext(ctx)
			if repo == "acme/daybreak" {
				if err != nil || out.String() != "dry-run: would PATCH /api/projects/1 map[repo:acme/daybreak]\n" {
					t.Errorf("preview: %v %s", err, out.String())
				}
			} else if e, ok := err.(*clierror.CLIError); !ok || e.Code != clierror.CodeUsage || !strings.Contains(e.Error(), "org/name") || strings.Contains(out.String(), "would PATCH") {
				t.Errorf("repo %q: expected usage error, got %v %s", repo, err, out.String())
			}
		}
	}
}

func TestProjectsUpdatePipelineID(t *testing.T) {
	var gotBody map[string]any
	var gotMethod, gotPath string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"name":"myproj","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if gotMethod != http.MethodPatch {
		t.Errorf("expected PATCH; got %s", gotMethod)
	}
	if gotPath != "/api/projects/19" {
		t.Errorf("expected /api/projects/19; got %s", gotPath)
	}
	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if proj["pipeline_id"] != float64(9) {
		t.Errorf("expected pipeline_id=9; got %v", proj["pipeline_id"])
	}
	if !strings.Contains(out.String(), "19") {
		t.Errorf("expected project id in output; got: %s", out.String())
	}
}

func TestProjectsUpdateDisplayName(t *testing.T) {
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"name":"myproj","display_name":"New Name","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("display-name", "New Name")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if proj["display_name"] != "New Name" {
		t.Errorf("expected display_name=New Name; got %v", proj["display_name"])
	}
	if len(proj) != 1 {
		t.Errorf("expected exactly 1 field in project; got %d: %v", len(proj), proj)
	}
}

func TestProjectsUpdateMultipleFlags(t *testing.T) {
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"name":"myproj","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("git-branch", "main")
	_ = cmd.Flags().Set("display-name", "Foo")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if proj["git_branch"] != "main" {
		t.Errorf("expected git_branch=main; got %v", proj["git_branch"])
	}
	if proj["display_name"] != "Foo" {
		t.Errorf("expected display_name=Foo; got %v", proj["display_name"])
	}
	if len(proj) != 2 {
		t.Errorf("expected exactly 2 fields in project; got %d: %v", len(proj), proj)
	}
}

func TestProjectsUpdateUnsetFlagsOmitted(t *testing.T) {
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"name":"myproj","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	proj, _ := gotBody["project"].(map[string]any)
	if proj == nil {
		t.Fatal("expected project key in body")
	}
	if len(proj) != 1 {
		t.Errorf("expected exactly 1 field in project; got %d: %v", len(proj), proj)
	}
	for _, unwanted := range []string{"git_branch", "display_name", "environment_id", "container_image", "platform_id", "failure_policy", "fallback_agent_id"} {
		if _, ok := proj[unwanted]; ok {
			t.Errorf("unexpected field %q in project patch body", unwanted)
		}
	}
}

func TestProjectsUpdateNoFlags(t *testing.T) {
	var out bytes.Buffer
	ctx := makeCtx(t, "http://localhost", "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, []string{"19"})
	if err == nil {
		t.Fatal("expected error when no flags set")
	}
	if !strings.Contains(err.Error(), "no fields to update") {
		t.Errorf("expected 'no fields to update' in error; got: %v", err)
	}
}

func TestProjectsUpdateRejectsMalformedAgentSize(t *testing.T) {
	cmd := updateCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetContext(makeCtx(t, "", "tok", false, &out))
	if err := cmd.Flags().Set("agent-size-id", "12bad"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunE(cmd, []string{"1"}); err == nil || !strings.Contains(err.Error(), "agent size ID") || out.Len() != 0 {
		t.Fatalf("expected invalid agent size error with no output, got %v, %q", err, &out)
	}
}

func TestProjectsUpdate404(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"404","detail":"Not Found"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	err := cmd.RunE(cmd, []string{"nonexistent"})
	if err == nil {
		t.Fatal("expected error for 404")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not found") {
		t.Errorf("expected 'not found' in error; got: %v", err)
	}
}

func TestProjectsUpdate422(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = fmt.Fprint(w, `{"errors":[{"status":"422","detail":"pipeline not found"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "999")

	err := cmd.RunE(cmd, []string{"19"})
	if err == nil {
		t.Fatal("expected error for 422")
	}
	if !strings.Contains(err.Error(), "pipeline not found") {
		t.Errorf("expected 'pipeline not found' in error; got: %v", err)
	}
}

func TestProjectsUpdateJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{"name":"myproj","platform_id":"pf1"}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update json failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"attributes"`) {
		t.Errorf("expected JSON output with 'attributes' key; got:\n%s", got)
	}
	if !strings.Contains(got, "19") {
		t.Errorf("expected project id in JSON output; got:\n%s", got)
	}
}

func TestProjectsUpdateAuth(t *testing.T) {
	var gotAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if gotAuth != "Bearer test-token" {
		t.Errorf("expected Authorization: Bearer test-token; got: %s", gotAuth)
	}
}

func TestProjectsUpdateContentType(t *testing.T) {
	var gotCT string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = fmt.Fprint(w, `{"data":{"type":"projects","id":"19","attributes":{}}}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if gotCT != "application/json" {
		t.Errorf("expected Content-Type: application/json; got: %s", gotCT)
	}
}

func TestProjectsUpdateDryRun(t *testing.T) {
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
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: ts.URL, Token: "tok"})

	cmd := updateCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("pipeline-id", "9")

	if err := cmd.RunE(cmd, []string{"19"}); err != nil {
		t.Fatalf("update dry-run failed: %v", err)
	}
	if called {
		t.Error("dry-run should not make HTTP request")
	}
	got := out.String()
	if !strings.Contains(got, "dry-run") {
		t.Errorf("expected dry-run message; got: %s", got)
	}
}

func TestProjectsCreateDryRunByPlatformName(t *testing.T) {
	postCalled := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		if r.URL.Path == "/api/platforms" && r.Method == http.MethodGet {
			_, _ = fmt.Fprint(w, `{"data":[{"type":"platforms","id":"pf-rails","attributes":{"name":"rails","display_name":"Ruby on Rails"}}]}`)
			return
		}
		if r.URL.Path == "/api/projects" {
			postCalled = true
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	var out bytes.Buffer
	renderer := output.New(false, "", &out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{DryRun: true})
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: ts.URL, Token: "tok"})

	cmd := createCmd()
	_ = cmd.Flags().Set("repo", "acme/daybreak")
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	_ = cmd.Flags().Set("name", "DryProj")
	_ = cmd.Flags().Set("platform", "rails")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create dry-run by platform name failed: %v", err)
	}
	if postCalled {
		t.Error("dry-run should not POST to /api/projects")
	}
	got := out.String()
	if !strings.Contains(got, "dry-run") {
		t.Errorf("expected dry-run message; got: %s", got)
	}
	if !strings.Contains(got, "pf-rails") {
		t.Errorf("expected resolved platform_id in dry-run message; got: %s", got)
	}
}
