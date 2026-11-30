package topup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dotdevlabs/ctlkit/pkg/config"
	"github.com/dotdevlabs/ctlkit/pkg/ctxutil"
	"github.com/dotdevlabs/ctlkit/pkg/output"
)

const body402 = `{
	"errors":[{"status":"402","title":"Payment Required","detail":"Choose a product"}],
	"meta":{"enabled_rails":["human_link"],"fundable_products":[
		{"id":"trial_5h","kind":"trial","hours":5,"price_cents":100,"one_time":true,"available":true,"payment_rails":{"human_link":{"method":"GET","href":"https://checkout.stripe.com/trial"}}},
		{"id":"10h","kind":"topup","hours":10,"price_cents":200,"one_time":false,"available":true,"payment_rails":{"human_link":{"method":"GET","href":"https://checkout.stripe.com/topup"}}},
		{"id":"subscription","kind":"subscription_prepay","available":true,"payment_rails":{"human_link":{"method":"GET","href":"https://checkout.stripe.com/sub"}}}
	]}
}`

func makeCtx(t *testing.T, serverURL, token string, jsonMode bool, out io.Writer) context.Context {
	t.Helper()
	renderer := output.New(jsonMode, "", out, io.Discard)
	ctx := context.Background()
	ctx = ctxutil.WithRenderer(ctx, renderer)
	ctx = ctxutil.WithGlobalFlags(ctx, ctxutil.GlobalFlags{JSON: jsonMode})
	ctx = ctxutil.WithActiveContext(ctx, &config.Context{BaseURL: serverURL, Token: token})
	return ctx
}

func TestTopupCmdPrintsLink(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != fundingEndpoint {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("expected GET; got: %s", r.Method)
		}
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body402)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "test-token", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "https://checkout.stripe.com/topup") {
		t.Errorf("expected topup URL in output; got: %q", got)
	}
}

func TestTopupCmdTrialProduct(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body402)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	if err := cmd.Flags().Set("product", "trial"); err != nil {
		t.Fatalf("setting flag: %v", err)
	}

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "https://checkout.stripe.com/trial") {
		t.Errorf("expected trial URL in output; got: %q", got)
	}
}

func TestTopupCmdSubscriptionProduct(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body402)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	if err := cmd.Flags().Set("product", "subscription"); err != nil {
		t.Fatalf("setting flag: %v", err)
	}

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "https://checkout.stripe.com/sub") {
		t.Errorf("expected subscription URL in output; got: %q", got)
	}
}

func TestTopupCmdAuthError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":"unauthorized"}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "bad-token", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error on 401")
	}
	if strings.Contains(out.String(), "checkout.stripe.com") {
		t.Error("should not print checkout URL on auth error")
	}
}

func TestTopupCmdServerError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `{"errors":[{"detail":"internal error"}]}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error on 500")
	}
}

func TestTopupCmdUnexpectedSuccessStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err == nil || out.Len() != 0 {
		t.Fatalf("expected an error with no success output on undocumented 200; got %v, %s", err, &out)
	}
}

func TestTopupCmdMissingRail(t *testing.T) {
	body := `{"meta":{"enabled_rails":[],"fundable_products":[{"id":"10h","kind":"topup","available":true,"payment_rails":{}}]}}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error when human_link rail missing")
	}
	if !strings.Contains(err.Error(), "human_link") {
		t.Errorf("expected error about human_link; got: %v", err)
	}
}

func TestTopupCmdProductNotInBody(t *testing.T) {
	body := `{"meta":{"enabled_rails":[],"fundable_products":[{"id":"trial_5h","kind":"trial","available":true,"payment_rails":{}}]}}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", false, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error when product not found")
	}
	if !strings.Contains(err.Error(), "topup") {
		t.Errorf("expected error mentioning product key; got: %v", err)
	}
}

func TestTopupCmdJSONOutput(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, body402)
	}))
	defer ts.Close()

	var out bytes.Buffer
	ctx := makeCtx(t, ts.URL, "tok", true, &out)

	cmd := newCmdWithPayer(HumanLinkPayer{})
	cmd.SetContext(ctx)
	cmd.SetOut(&out)

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("expected no error; got: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"product"`) {
		t.Errorf("expected JSON with 'product' key; got: %q", got)
	}
	if !strings.Contains(got, `"url"`) {
		t.Errorf("expected JSON with 'url' key; got: %q", got)
	}
	if !strings.Contains(got, "https://checkout.stripe.com/topup") {
		t.Errorf("expected topup URL in JSON output; got: %q", got)
	}
}

// A funding envelope that still advertises removed crypto rails, with the old
// wallet environment variables set, must be handled through hosted checkout
// only and never contact a *_payments endpoint.
func TestTopupCmdIgnoresRemovedCryptoRails(t *testing.T) {
	t.Setenv("LOOPCTL_ARBITRUM_PRIVATE_KEY", strings.Repeat("0", 63)+"1")
	t.Setenv("LOOPCTL_LN_HOST", "127.0.0.1:1")
	t.Setenv("LOOPCTL_LN_MACAROON_HEX", "00")
	const legacy = `{"meta":{"fundable_products":[{"id":"10h","kind":"topup","available":true,"payment_rails":{
		"human_link":{"method":"GET","href":"https://checkout.stripe.com/topup"},
		"x402":{"params":{"package_id":"10h"}},
		"lightning":{"params":{"package_id":"10h"}}}}]}}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "_payments") {
			t.Errorf("unexpected payment request: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = fmt.Fprint(w, legacy)
	}))
	defer ts.Close()

	var out bytes.Buffer
	cmd := NewCmd()
	cmd.SetContext(makeCtx(t, ts.URL, "tok", false, &out))
	cmd.SetOut(&out)
	if err := cmd.Flags().Set("product", "10h"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("topup: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "https://checkout.stripe.com/topup" {
		t.Errorf("output = %q", got)
	}
}
