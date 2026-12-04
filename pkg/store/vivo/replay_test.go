package vivo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/KevinGong2013/apkgo/v4/pkg/apkgo"
	"github.com/KevinGong2013/apkgo/v4/pkg/httptrace"
	"github.com/KevinGong2013/apkgo/v4/pkg/store"
)

// The fixture is a real app.query.details answer (recorded with
// --http-trace, account data replaced) for a submission the developer
// withdrew: status 5.
func TestAuditFromRecording(t *testing.T) {
	rp, err := httptrace.ReplayFile("testdata/audit-withdrawn.trace.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	ctx := httptrace.WithReplay(context.Background(), rp.MatchQuery("method"))
	res, ok := store.QueryAudit(ctx, "vivo", map[string]string{"access_key": "key", "access_secret": "secret"},
		store.AuditQuery{Package: "com.example.app"})
	if !ok || res.Error != "" {
		t.Fatalf("audit: ok=%v error=%q", ok, res.Error)
	}
	if res.State != store.AuditWithdrawn || res.Detail != "上架状态：待上架" || res.VersionName != "1.9.6" || res.VersionCode != 4235 {
		t.Errorf("result = %+v", res)
	}

	sent := rp.Sent()
	if len(sent) != 1 || len(rp.Remaining()) != 0 {
		t.Fatalf("%d requests sent, %d recorded unused", len(sent), len(rp.Remaining()))
	}
	for _, want := range []string{"method=app.query.details", "packageName=com.example.app", "access_key=key", "sign_method=HMAC-SHA256"} {
		if !strings.Contains(sent[0].URL, want) {
			t.Errorf("request %s lacks %s", sent[0].URL, want)
		}
	}
}

// The dispatchers take a context only to hand it on: a nil one must keep
// working (callers that only probe whether a store is registered pass it).
func TestDispatchersAcceptNilContext(t *testing.T) {
	//nolint:staticcheck // nil contexts are the point
	var ctx context.Context
	if res, ok := store.QueryAudit(ctx, "vivo", map[string]string{}, store.AuditQuery{}); !ok || res.Error == "" {
		t.Errorf("QueryAudit(nil ctx) = %+v, %v; want the missing-credentials error", res, ok)
	}
	if _, ok := store.Diagnose(ctx, "vivo", map[string]string{}, store.DiagnoseHint{}); !ok {
		t.Error("Diagnose(nil ctx): not dispatched")
	}
	if res, ok := store.FetchListing(ctx, "vivo", map[string]string{}, store.ListingQuery{}); !ok || res.Error == "" {
		t.Errorf("FetchListing(nil ctx) = %+v, %v", res, ok)
	}
	if _, err := store.CreateContext(ctx, "vivo", map[string]string{}); err == nil {
		t.Error("CreateContext(nil ctx) with no credentials succeeded")
	}
}

func TestAuditReviewAndSaleStatus(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		saleStatus   any // nil omits the optional field
		wantState    store.AuditState
		wantDetail   string
		wantResolved bool
	}{
		{"approved and on sale", 3, 1, store.AuditApproved, "上架状态：已上架", true},
		{"approved pending scheduled release", 3, 0, store.AuditApproved, "上架状态：待上架", true},
		{"approved and off sale", 3, 2, store.AuditApproved, "上架状态：已下架", true},
		{"approved with no sale status", 3, nil, store.AuditApproved, "", true},
		{"under review with sale status", 2, 1, store.AuditReviewing, "上架状态：已上架", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := map[string]any{"status": tc.status, "versionCode": 26, "versionName": "1.0.2"}
			if tc.saleStatus != nil {
				data["saleStatus"] = tc.saleStatus
			}
			body, err := json.Marshal(map[string]any{"code": 0, "data": data})
			if err != nil {
				t.Fatal(err)
			}
			ex := httptrace.Exchange{Store: "vivo", Method: "POST", URL: vivoBaseURL, Status: 200,
				Response: &httptrace.Message{JSON: body},
			}
			ctx := httptrace.WithReplay(context.Background(), httptrace.Replay([]httptrace.Exchange{ex}))
			result, ok := store.QueryAudit(ctx, "vivo", map[string]string{"access_key": "key", "access_secret": "secret"}, store.AuditQuery{Package: "com.example.app"})
			if !ok || result.Error != "" || result.State != tc.wantState || result.VersionCode != 26 || result.Detail != tc.wantDetail {
				t.Fatalf("result = %+v (supported=%t)", result, ok)
			}
			// The watch loop stops on this same report-level predicate.
			report := apkgo.AuditReport{Stores: []apkgo.AuditStoreResult{{AuditResult: result, Supported: ok}}}
			if got := report.AllResolved(); got != tc.wantResolved {
				t.Errorf("AllResolved() = %t, want %t", got, tc.wantResolved)
			}
		})
	}
}
