package xiaomi

import (
	"context"
	"strings"
	"testing"

	"github.com/KevinGong2013/apkgo/v4/pkg/httptrace"
	"github.com/KevinGong2013/apkgo/v4/pkg/store"
)

// The fixture is a real dev/query answer (recorded with --http-trace,
// account data replaced) for an app whose live version is the latest one.
func TestAuditFromRecording(t *testing.T) {
	rp, err := httptrace.ReplayFile("testdata/audit-live.trace.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	cfg := map[string]string{"email": "dev@example.com", "private_key": "password"}
	q := store.AuditQuery{Package: "com.example.app"}
	res, ok := store.QueryAudit(httptrace.WithReplay(context.Background(), rp), "xiaomi", cfg, q)
	if !ok || res.Error != "" {
		t.Fatalf("audit: ok=%v error=%q", ok, res.Error)
	}
	if res.State != store.AuditApproved || res.VersionName != "1.9.5" || res.LiveVersionName != "1.9.5" || res.VersionCode != 4234 || res.LiveVersionCode != 4234 {
		t.Errorf("result = %+v", res)
	}

	sent := rp.Sent()
	if len(sent) != 1 || len(rp.Remaining()) != 0 {
		t.Fatalf("%d requests sent, %d recorded unused", len(sent), len(rp.Remaining()))
	}
	form := sent[0].Request.Form
	if !strings.Contains(strings.Join(form["RequestData"], ""), `"packageName":"com.example.app"`) || len(form["SIG"]) != 1 {
		t.Errorf("request form = %v", form)
	}
}

func TestAuditUsesOnlineVersionCode(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		response              string
		target, version, live int32
		wantState             store.AuditState
	}{
		{"package only, new build not on sale", `{"versionCode":30,"versionName":"1.0.2","onlineVersionCode":29}`, 0, 30, 29, store.AuditUnknown},
		{"requested build not on sale", `{"versionCode":30,"onlineVersionCode":29}`, 30, 30, 29, store.AuditUnknown},
		{"requested build on sale", `{"versionCode":30,"versionName":"1.0.2","onlineVersionCode":29}`, 29, 29, 29, store.AuditApproved},
		{"different newer build on sale", `{"versionCode":30,"onlineVersionCode":30}`, 29, 29, 30, store.AuditUnknown},
		{"nothing on sale", `{"versionCode":30,"onlineVersionCode":0}`, 0, 30, 0, store.AuditUnknown},
		{"missing online field", `{"versionCode":30}`, 0, 30, 0, store.AuditUnknown},
		{"missing package version", `{"onlineVersionCode":29}`, 0, 0, 29, store.AuditUnknown},
		{"both codes zero", `{"versionCode":0,"onlineVersionCode":0}`, 0, 0, 0, store.AuditUnknown},
		{"no package record", "null", 30, 30, 0, store.AuditUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex := httptrace.Exchange{Store: "xiaomi", Method: "POST", Status: 200,
				URL: xiaomiBaseURL + "/dev/query", Response: &httptrace.Message{
					Headers: map[string]string{"Content-Type": "application/json"},
					JSON:    []byte(`{"result":0,"packageInfo":` + tc.response + "}"),
				},
			}
			ctx := httptrace.WithReplay(context.Background(), httptrace.Replay([]httptrace.Exchange{ex}))
			result, _ := store.QueryAudit(ctx, "xiaomi", map[string]string{"email": "dev@example.com", "private_key": "password"}, store.AuditQuery{Package: "com.example.app", VersionCode: tc.target})
			if result.Error != "" || result.State != tc.wantState || result.LiveVersionCode != tc.live || result.LiveVersionName != "" || result.VersionCode != tc.version {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}
