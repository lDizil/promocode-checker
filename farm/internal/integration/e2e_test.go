package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	farmv1 "github.com/lDizil/promocode-checker/farm/gen/farm/v1"
	farmcrypto "github.com/lDizil/promocode-checker/farm/internal/crypto"
	"github.com/lDizil/promocode-checker/farm/internal/database"
	"github.com/lDizil/promocode-checker/farm/internal/dispatcher"
	"github.com/lDizil/promocode-checker/farm/internal/domain"
	"github.com/lDizil/promocode-checker/farm/internal/grpcserver"
	"github.com/lDizil/promocode-checker/farm/internal/httpapi"
	"github.com/lDizil/promocode-checker/farm/internal/storage/postgres"
	"github.com/lDizil/promocode-checker/farm/internal/testutil"
)

const (
	testConsumerToken = "consumer-token-0123456789abcdef0123456789"
	testAdminToken    = "admin-token-0123456789abcdef0123456789abc"
	testNodeToken     = "node-token-0123456789abcdef0123456789abcd"
)

type testStack struct {
	httpSrv    *httptest.Server
	grpcClient farmv1.FarmRunnerServiceClient
	disp       *dispatcher.Dispatcher
	now        *time.Time
}

func newTestStack(t *testing.T) *testStack {
	t.Helper()
	pool := testutil.OpenMigratedPool(t)
	cipher, err := farmcrypto.NewCipher(bytes.Repeat([]byte{0x77}, farmcrypto.KeySize))
	require.NoError(t, err)

	cur := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return cur }

	store := postgres.NewStore(pool).WithClock(clock)
	disp, err := dispatcher.New(pool, cipher, dispatcher.Config{
		LeaseGracePeriod:       15 * time.Second,
		ExpiredSessionCooldown: 60 * time.Second,
		NodeHeartbeatTTL:       45 * time.Second,
	}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	disp.WithClock(clock)

	handler, err := httpapi.New(httpapi.Dependencies{
		Store:         store,
		Cipher:        cipher,
		ConsumerToken: testConsumerToken,
		AdminToken:    testAdminToken,
		CheckReady: func(ctx context.Context) error {
			return database.Ready(ctx, pool)
		},
		Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)
	httpSrv := httptest.NewServer(handler)
	t.Cleanup(httpSrv.Close)

	grpcSrv, err := grpcserver.NewGRPCServer(grpcserver.Dependencies{
		Store:                store,
		Dispatcher:           disp,
		NodeToken:            testNodeToken,
		HeartbeatIntervalSec: 15,
		Logger:               slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)

	lis := bufconn.Listen(1024 * 1024)
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(func() {
		grpcSrv.Stop()
		_ = lis.Close()
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return &testStack{
		httpSrv:    httpSrv,
		grpcClient: farmv1.NewFarmRunnerServiceClient(conn),
		disp:       disp,
		now:        &cur,
	}
}

func (s *testStack) nodeCtx(ctx context.Context) context.Context {
	return metadata.NewOutgoingContext(ctx, metadata.Pairs(grpcserver.NodeAuthHeader, testNodeToken))
}

func doJSONRequest(t *testing.T, method, url, token string, body any) (statusCode int, respBody []byte, headers http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, reader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	respBody, err = io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, respBody, resp.Header
}

func TestEndToEndControlPlaneFlow(t *testing.T) {
	stack := newTestStack(t)
	ctx := t.Context()

	// 1. Health & Ready endpoints work unauthenticated.
	code, body, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/health", "", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"status":"ok"}`, string(body))

	code, body, _ = doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/ready", "", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"status":"ready"}`, string(body))

	// 2. Auth enforcement across Consumer REST, Admin REST, and gRPC (unary + stream).
	code, _, _ = doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/capabilities", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _, _ = doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/capabilities", testAdminToken, nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _, _ = doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/sessions", testConsumerToken, nil)
	assert.Equal(t, http.StatusUnauthorized, code)

	_, err := stack.grpcClient.RegisterNode(ctx, &farmv1.RegisterNodeRequest{
		NodeInfo: &farmv1.NodeInfo{Name: "unauth", NodeType: "web"},
	})
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	unauthStream, err := stack.grpcClient.Heartbeat(ctx)
	require.NoError(t, err)
	_, err = unauthStream.Recv()
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	// 3. Admin adds proxy with encrypted auth + encrypted session for yandex-lavka.
	code, proxyBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/proxies", testAdminToken, map[string]any{
		"label":    "mow-proxy-1",
		"scheme":   "http",
		"endpoint": "127.0.0.1:8888",
		"username": "farm",
		"password": "super-secret-proxy-password",
		"region":   "RU-MOW",
	})
	require.Equal(t, http.StatusCreated, code)
	assert.NotContains(t, string(proxyBody), "super-secret-proxy-password")
	var createdProxy domain.Proxy
	require.NoError(t, json.Unmarshal(proxyBody, &createdProxy))
	assert.True(t, createdProxy.HasAuth)

	storageStateJSON := `{"cookies":[{"name":"Session_id","value":"fixture-cookie-123"}]}`
	code, sessBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
		"merchant_slug": "yandex-lavka",
		"platform":      "web",
		"customer_type": "new",
		"region":        "RU-MOW",
		"account_label": "lavka-pilot-1",
		"auth_state":    storageStateJSON,
		"proxy_id":      createdProxy.ID,
		"notes":         "pilot test account",
	})
	require.Equal(t, http.StatusCreated, code)
	assert.NotContains(t, string(sessBody), "fixture-cookie-123")
	var createdSess domain.Session
	require.NoError(t, json.Unmarshal(sessBody, &createdSess))
	assert.True(t, createdSess.HasAuthState)

	// Verify GET /admin/v1/sessions also never leaks auth_state.
	code, listSessBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/sessions?merchant_slug=yandex-lavka", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, string(listSessBody), "fixture-cookie-123")

	// 4. gRPC Runner registers node & sends bidirectional heartbeat.
	nodeCtx := stack.nodeCtx(ctx)
	regResp, err := stack.grpcClient.RegisterNode(nodeCtx, &farmv1.RegisterNodeRequest{
		NodeInfo: &farmv1.NodeInfo{
			Name:     "playwright-node-1",
			NodeType: "web",
			Version:  "0.1.0",
			Metadata: map[string]string{"host": "exit-1"},
		},
		Devices: []*farmv1.DeviceDescriptor{
			{ExternalId: "pw-desktop-1", Platform: "web", OsVersion: "linux"},
			{ExternalId: "pw-mobile-1", Platform: "mobile_web", OsVersion: "linux"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "online", regResp.GetStatus())
	assert.Equal(t, int32(15), regResp.GetHeartbeatIntervalSec())
	require.Len(t, regResp.GetDevices(), 2)

	hbStream, err := stack.grpcClient.Heartbeat(nodeCtx)
	require.NoError(t, err)
	bat := int32(95)
	temp := float32(34.5)
	require.NoError(t, hbStream.Send(&farmv1.HeartbeatRequest{
		NodeId: regResp.GetNodeId(),
		Devices: []*farmv1.DeviceHeartbeat{
			{ExternalId: "pw-desktop-1", SlotStatus: "idle", BatteryPct: &bat, TempC: &temp},
		},
	}))
	hbResp, err := hbStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "online", hbResp.GetNodeStatus())
	require.Len(t, hbResp.GetDirectives(), 2)
	require.NoError(t, hbStream.CloseSend())

	// 5. Consumer checks capabilities -> yandex-lavka available=true, kuper available=false (no session).
	code, capsBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/capabilities", testConsumerToken, nil)
	require.Equal(t, http.StatusOK, code)
	var caps domain.Capabilities
	require.NoError(t, json.Unmarshal(capsBody, &caps))
	require.Len(t, caps.Merchants, 2)
	assert.Equal(t, "kuper", caps.Merchants[0].MerchantSlug)
	assert.False(t, caps.Merchants[0].Available)
	assert.Equal(t, "yandex-lavka", caps.Merchants[1].MerchantSlug)
	assert.True(t, caps.Merchants[1].Available)
	assert.Equal(t, []string{"web"}, caps.Merchants[1].Platforms)
	assert.Equal(t, 1, caps.Merchants[1].HealthySessions)
	assert.Equal(t, 1, caps.Merchants[1].OnlineSlots)
	assert.Equal(t, []string{"new"}, caps.Merchants[1].CustomerTypes)
	assert.Equal(t, []string{"RU-MOW"}, caps.Merchants[1].Regions)

	// 6. Consumer submits check + tests idempotency match, conflict (409), unavailable adapter (422), cancel (200/409).
	checkPayload := map[string]any{
		"idempotency_key": "check-e2e-1",
		"merchant_slug":   "yandex-lavka",
		"code":            "LAVKA300",
		"platform":        "web",
		"customer_type":   "new",
		"region":          "RU-MOW",
		"basket_hint":     map[string]any{"min_order_minor": 150000, "currency": "RUB"},
		"priority":        "admin",
		"timeout_sec":     90,
	}
	code, createBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, checkPayload)
	require.Equal(t, http.StatusAccepted, code)
	var created struct {
		JobID  string `json:"job_id"`
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(createBody, &created))
	assert.Equal(t, "queued", created.Status)

	// Idempotent replay returns same job_id with 202.
	code, replayBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, checkPayload)
	require.Equal(t, http.StatusAccepted, code)
	assert.Contains(t, string(replayBody), created.JobID)

	// Same idempotency_key with different code -> 409 idempotency_conflict.
	conflictPayload := map[string]any{
		"idempotency_key": "check-e2e-1",
		"merchant_slug":   "yandex-lavka",
		"code":            "DIFFERENT",
		"platform":        "web",
		"customer_type":   "new",
	}
	code, conflictBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, conflictPayload)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, string(conflictBody), `"idempotency_conflict"`)

	// Unknown merchant -> 422 adapter_unavailable.
	code, unavailBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
		"idempotency_key": "check-unknown",
		"merchant_slug":   "unknown-shop",
		"code":            "TEST",
		"platform":        "web",
	})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, string(unavailBody), `"adapter_unavailable"`)

	// Cancel a queued job -> 200 idempotent.
	code, cancelCreateBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
		"idempotency_key": "check-to-cancel",
		"merchant_slug":   "yandex-lavka",
		"code":            "CANCELME",
		"platform":        "web",
	})
	require.Equal(t, http.StatusAccepted, code)
	var toCancel struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal(cancelCreateBody, &toCancel))

	code, cancelRespBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks/"+toCancel.JobID+"/cancel", testConsumerToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(cancelRespBody), `"cancelled"`)
	// Second cancel is idempotent.
	code, _, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks/"+toCancel.JobID+"/cancel", testConsumerToken, nil)
	assert.Equal(t, http.StatusOK, code)

	// 7. Runner leases check-e2e-1 -> verifies decrypted auth_state_json and proxy_url!
	leaseResp, err := stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{
		NodeId:         regResp.GetNodeId(),
		AvailableSlots: []string{"pw-desktop-1"},
	})
	require.NoError(t, err)
	require.True(t, leaseResp.GetHasJob())
	lease := leaseResp.GetJob()
	assert.Equal(t, created.JobID, lease.GetJobId())
	assert.Equal(t, "LAVKA300", lease.GetCode())
	assert.JSONEq(t, storageStateJSON, lease.GetAuthStateJson())
	assert.Equal(t, "http://farm:super-secret-proxy-password@127.0.0.1:8888", lease.GetProxyUrl())

	// Cancelling a running job returns 409 Conflict.
	code, _, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks/"+created.JobID+"/cancel", testConsumerToken, nil)
	assert.Equal(t, http.StatusConflict, code)

	// 8. Runner reports applied outcome -> Consumer GET /internal/v1/checks/{job_id} matches exact wire contract.
	discountMinor := int64(30000)
	repResp, err := stack.grpcClient.ReportResult(nodeCtx, &farmv1.ReportResultRequest{
		NodeId:                regResp.GetNodeId(),
		JobId:                 created.JobID,
		Outcome:               "applied",
		DiscountMinor:         &discountMinor,
		Currency:              "RUB",
		AppliedConditionsNote: "Корзина 1 650 ₽",
		SessionHealth:         "ok",
	})
	require.NoError(t, err)
	assert.True(t, repResp.GetAccepted())
	assert.Equal(t, "completed", repResp.GetJobStatus())

	code, statusBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/checks/"+created.JobID, testConsumerToken, nil)
	require.Equal(t, http.StatusOK, code)
	var consumerView map[string]any
	require.NoError(t, json.Unmarshal(statusBody, &consumerView))
	assert.Equal(t, created.JobID, consumerView["job_id"])
	assert.Equal(t, "completed", consumerView["status"])
	assert.Equal(t, "applied", consumerView["outcome"])
	assert.InDelta(t, float64(30000), consumerView["discount_minor"], 0.001)
	assert.Equal(t, "RUB", consumerView["currency"])
	assert.Nil(t, consumerView["reject_reason"])
	assert.Nil(t, consumerView["inconclusive_reason"])
	_, leaksCode := consumerView["code"]
	assert.False(t, leaksCode, "consumer status endpoint must not leak internal fields")

	// 9. Second check: rejected (min_order).
	*stack.now = stack.now.Add(10 * time.Second)
	code, rejCreateBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
		"idempotency_key": "check-e2e-2",
		"merchant_slug":   "yandex-lavka",
		"code":            "MIN2000",
		"platform":        "web",
		"customer_type":   "new",
	})
	require.Equal(t, http.StatusAccepted, code)
	var rejJob struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal(rejCreateBody, &rejJob))

	lease2, err := stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{NodeId: regResp.GetNodeId()})
	require.NoError(t, err)
	require.True(t, lease2.GetHasJob())
	_, err = stack.grpcClient.ReportResult(nodeCtx, &farmv1.ReportResultRequest{
		NodeId:        regResp.GetNodeId(),
		JobId:         rejJob.JobID,
		Outcome:       "rejected",
		RejectReason:  "min_order",
		RawReason:     "Минимальная сумма заказа 2000 ₽",
		SessionHealth: "ok",
	})
	require.NoError(t, err)

	code, rejStatusBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/checks/"+rejJob.JobID, testConsumerToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(rejStatusBody), `"reject_reason":"min_order"`)

	// 10. Third check: inconclusive (captcha) with PNG & HTML artifacts; circuit breaker threshold=1 opens circuit -> Admin debug + artifact download + reset-circuit!
	code, _, _ = doJSONRequest(t, http.MethodPut, stack.httpSrv.URL+"/admin/v1/adapters/yandex-lavka", testAdminToken, map[string]any{
		"circuit_failure_threshold": 1,
		"cooldown_sec":              300,
	})
	require.Equal(t, http.StatusOK, code)

	*stack.now = stack.now.Add(10 * time.Second)
	code, incCreateBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
		"idempotency_key": "check-e2e-3",
		"merchant_slug":   "yandex-lavka",
		"code":            "CAPTCHA1",
		"platform":        "web",
		"customer_type":   "new",
	})
	require.Equal(t, http.StatusAccepted, code)
	var incJob struct {
		JobID string `json:"job_id"`
	}
	require.NoError(t, json.Unmarshal(incCreateBody, &incJob))

	lease3, err := stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{NodeId: regResp.GetNodeId()})
	require.NoError(t, err)
	require.True(t, lease3.GetHasJob())

	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	htmlBytes := []byte("<html><script>alert(1)</script></html>")
	_, err = stack.grpcClient.ReportResult(nodeCtx, &farmv1.ReportResultRequest{
		NodeId:             regResp.GetNodeId(),
		JobId:              incJob.JobID,
		Outcome:            "inconclusive",
		InconclusiveReason: "captcha",
		SessionHealth:      "captcha",
		Artifacts: []*farmv1.JobArtifact{
			{Kind: "screenshot", ContentType: "image/png", Data: pngBytes, MetaJson: `{"step":"cart"}`},
			{Kind: "html", ContentType: "text/html", Data: htmlBytes},
		},
	})
	require.NoError(t, err)

	// Admin inspects /debug and downloads both artifacts.
	code, debugBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/jobs/"+incJob.JobID+"/debug", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	var debugResp domain.JobDebug
	require.NoError(t, json.Unmarshal(debugBody, &debugResp))
	assert.Equal(t, "CAPTCHA1", debugResp.Code)
	require.Len(t, debugResp.Artifacts, 2)
	assert.Equal(t, len(pngBytes), debugResp.Artifacts[0].SizeBytes)

	code, dlPNG, pngHdr := doJSONRequest(
		t, http.MethodGet,
		stack.httpSrv.URL+"/admin/v1/jobs/"+incJob.JobID+"/artifacts/"+debugResp.Artifacts[0].ID.String(),
		testAdminToken, nil,
	)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "image/png", pngHdr.Get("Content-Type"))
	assert.Equal(t, "nosniff", pngHdr.Get("X-Content-Type-Options"))
	assert.Equal(t, pngBytes, dlPNG)

	code, dlHTML, htmlHdr := doJSONRequest(
		t, http.MethodGet,
		stack.httpSrv.URL+"/admin/v1/jobs/"+incJob.JobID+"/artifacts/"+debugResp.Artifacts[1].ID.String(),
		testAdminToken, nil,
	)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "text/plain; charset=utf-8", htmlHdr.Get("Content-Type"))
	assert.Equal(t, "attachment", htmlHdr.Get("Content-Disposition"))
	assert.Equal(t, "nosniff", htmlHdr.Get("X-Content-Type-Options"))
	assert.Equal(t, htmlBytes, dlHTML)

	// Circuit is now open; Admin resets circuit & clears session cooldown.
	code, resetBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/adapters/yandex-lavka/reset-circuit", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(resetBody), `"circuit_state":"closed"`)

	code, patchSessBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/sessions/"+createdSess.ID.String(), testAdminToken, map[string]any{
		"reset_cooldown": true,
	})
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(patchSessBody), `"status":"ready"`)

	// Admin drains device -> verify Heartbeat directive reflects draining!
	deviceID := regResp.GetDevices()[0].GetDeviceId()
	code, _, _ = doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/devices/"+deviceID, testAdminToken, map[string]any{
		"rotation_status": "draining",
	})
	require.Equal(t, http.StatusOK, code)

	hb2, err := stack.grpcClient.Heartbeat(nodeCtx)
	require.NoError(t, err)
	require.NoError(t, hb2.Send(&farmv1.HeartbeatRequest{NodeId: regResp.GetNodeId()}))
	hb2Resp, err := hb2.Recv()
	require.NoError(t, err)
	foundDraining := false
	for _, dir := range hb2Resp.GetDirectives() {
		if dir.GetExternalId() == "pw-desktop-1" && dir.GetRotationStatus() == "draining" {
			foundDraining = true
		}
	}
	assert.True(t, foundDraining)
	require.NoError(t, hb2.CloseSend())

	// Admin jobs list filter works.
	code, jobsBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/jobs?merchant_slug=yandex-lavka&outcome=applied&limit=10&offset=0", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(jobsBody), `"total":1`)
}

func TestAdminCRUDEndpointsAndValidation(t *testing.T) {
	stack := newTestStack(t)
	ctx := t.Context()

	// Register a node so /admin/v1/nodes and /admin/v1/devices return items.
	regResp, err := stack.grpcClient.RegisterNode(stack.nodeCtx(ctx), &farmv1.RegisterNodeRequest{
		NodeInfo: &farmv1.NodeInfo{Name: "crud-node", NodeType: "web", Version: "1.0.0"},
		Devices:  []*farmv1.DeviceDescriptor{{ExternalId: "slot-a", Platform: "web"}},
	})
	require.NoError(t, err)

	code, nodesBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/nodes", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(nodesBody), `"crud-node"`)

	code, devBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/devices?platform=web&node_id="+regResp.GetNodeId(), testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(devBody), `"slot-a"`)

	// Proxy create -> patch (clear_auth) -> list -> delete.
	code, _, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/proxies", testAdminToken, map[string]any{
		"label":    "bad-endpoint",
		"scheme":   "http",
		"endpoint": "user:pass@127.0.0.1:8080",
	})
	assert.Equal(t, http.StatusBadRequest, code, "endpoint must reject embedded credentials")

	code, pBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/proxies", testAdminToken, map[string]any{
		"label":    "crud-proxy",
		"scheme":   "socks5",
		"endpoint": "10.0.0.20:1080",
		"username": "u",
		"password": "p",
	})
	require.Equal(t, http.StatusCreated, code)
	var proxy domain.Proxy
	require.NoError(t, json.Unmarshal(pBody, &proxy))
	assert.True(t, proxy.HasAuth)

	code, pPatchedBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/proxies/"+proxy.ID.String(), testAdminToken, map[string]any{
		"clear_auth":    true,
		"health_status": "degraded",
	})
	require.Equal(t, http.StatusOK, code)
	var patchedProxy domain.Proxy
	require.NoError(t, json.Unmarshal(pPatchedBody, &patchedProxy))
	assert.False(t, patchedProxy.HasAuth)
	assert.Equal(t, "degraded", patchedProxy.HealthStatus)

	code, listProxiesBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/proxies", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(listProxiesBody), `"crud-proxy"`)

	code, _, _ = doJSONRequest(t, http.MethodDelete, stack.httpSrv.URL+"/admin/v1/proxies/"+proxy.ID.String(), testAdminToken, nil)
	assert.Equal(t, http.StatusNoContent, code)

	// Adapter create new merchant + list adapters.
	code, adapterBody, _ := doJSONRequest(t, http.MethodPut, stack.httpSrv.URL+"/admin/v1/adapters/vkusvill", testAdminToken, map[string]any{
		"display_name": "ВкусВилл",
		"platforms":    []string{"web"},
		"enabled":      true,
		"max_rps":      0.5,
		"cooldown_sec": 180,
		"config_json":  map[string]any{"pilot": false},
	})
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(adapterBody), `"vkusvill"`)

	code, adaptersBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/admin/v1/adapters", testAdminToken, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(adaptersBody), `"vkusvill"`)

	// Session create (JSON object auth_state) -> rotate auth_state -> delete.
	code, sBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
		"merchant_slug": "vkusvill",
		"platform":      "web",
		"account_label": "vv-1",
		"auth_state":    map[string]any{"cookies": []any{map[string]any{"name": "sid", "value": "obj-secret-1"}}},
	})
	require.Equal(t, http.StatusCreated, code)
	assert.NotContains(t, string(sBody), "obj-secret-1")
	var sess domain.Session
	require.NoError(t, json.Unmarshal(sBody, &sess))

	code, rotBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/sessions/"+sess.ID.String(), testAdminToken, map[string]any{
		"auth_state": map[string]any{"cookies": []any{map[string]any{"name": "sid", "value": "rotated-secret-2"}}},
		"notes":      "rotated",
	})
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, string(rotBody), "rotated-secret-2")
	assert.Contains(t, string(rotBody), `"rotated"`)

	code, _, _ = doJSONRequest(t, http.MethodDelete, stack.httpSrv.URL+"/admin/v1/sessions/"+sess.ID.String(), testAdminToken, nil)
	assert.Equal(t, http.StatusNoContent, code)
}

func TestReviewRegressionSuite(t *testing.T) {
	t.Run("patch session and proxy with ready/healthy plus reset_cooldown has no duplicate SET", func(t *testing.T) {
		stack := newTestStack(t)

		code, pBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/proxies", testAdminToken, map[string]any{
			"label":         "reg-proxy",
			"scheme":        "http",
			"endpoint":      "10.0.0.50:8080",
			"health_status": "degraded",
		})
		require.Equal(t, http.StatusCreated, code)
		var proxy domain.Proxy
		require.NoError(t, json.Unmarshal(pBody, &proxy))

		code, patchedProxyBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/proxies/"+proxy.ID.String(), testAdminToken, map[string]any{
			"health_status":  "healthy",
			"reset_cooldown": true,
		})
		require.Equal(t, http.StatusOK, code)
		var patchedProxy domain.Proxy
		require.NoError(t, json.Unmarshal(patchedProxyBody, &patchedProxy))
		assert.Equal(t, domain.ProxyHealthHealthy, patchedProxy.HealthStatus)
		assert.Nil(t, patchedProxy.CooldownUntil)
		assert.Equal(t, 0, patchedProxy.FailCount)

		code, sBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
			"merchant_slug": "yandex-lavka",
			"platform":      "web",
			"account_label": "reg-sess-1",
			"auth_state":    `{"cookies":[]}`,
			"status":        "cooldown",
		})
		require.Equal(t, http.StatusCreated, code)
		var sess domain.Session
		require.NoError(t, json.Unmarshal(sBody, &sess))

		code, patchedSessBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/sessions/"+sess.ID.String(), testAdminToken, map[string]any{
			"status":         "ready",
			"reset_cooldown": true,
		})
		require.Equal(t, http.StatusOK, code)
		var patchedSess domain.Session
		require.NoError(t, json.Unmarshal(patchedSessBody, &patchedSess))
		assert.Equal(t, domain.SessionStatusReady, patchedSess.Status)
		assert.Nil(t, patchedSess.CooldownUntil)
		assert.Equal(t, 0, patchedSess.FailStreak)
	})

	t.Run("patch busy session returns 409 conflict", func(t *testing.T) {
		stack := newTestStack(t)
		nodeCtx := stack.nodeCtx(t.Context())

		regResp, err := stack.grpcClient.RegisterNode(nodeCtx, &farmv1.RegisterNodeRequest{
			NodeInfo: &farmv1.NodeInfo{Name: "busy-node", NodeType: "web"},
			Devices:  []*farmv1.DeviceDescriptor{{ExternalId: "slot-1", Platform: "web"}},
		})
		require.NoError(t, err)

		code, sBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
			"merchant_slug": "yandex-lavka",
			"platform":      "web",
			"account_label": "busy-sess",
			"auth_state":    `{"cookies":[]}`,
		})
		require.Equal(t, http.StatusCreated, code)
		var sess domain.Session
		require.NoError(t, json.Unmarshal(sBody, &sess))

		code, _, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
			"idempotency_key": "busy-check-1",
			"merchant_slug":   "yandex-lavka",
			"code":            "BUSY1",
			"platform":        "web",
		})
		require.Equal(t, http.StatusAccepted, code)

		leaseResp, err := stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{NodeId: regResp.GetNodeId()})
		require.NoError(t, err)
		require.True(t, leaseResp.GetHasJob())

		// Mutating status or auth_state on a busy session must fail with 409 Conflict.
		code, _, _ = doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/sessions/"+sess.ID.String(), testAdminToken, map[string]any{
			"status": "disabled",
		})
		assert.Equal(t, http.StatusConflict, code)

		code, _, _ = doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/sessions/"+sess.ID.String(), testAdminToken, map[string]any{
			"auth_state": `{"cookies":[{"name":"rotated","value":"x"}]}`,
		})
		assert.Equal(t, http.StatusConflict, code)
	})

	t.Run("capabilities require per-platform live intersection", func(t *testing.T) {
		stack := newTestStack(t)
		nodeCtx := stack.nodeCtx(t.Context())

		// Add a web session for yandex-lavka, but register ONLY a mobile_web slot.
		code, _, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
			"merchant_slug": "yandex-lavka",
			"platform":      "web",
			"customer_type": "new",
			"region":        "RU-MOW",
			"account_label": "lavka-web-only",
			"auth_state":    `{"cookies":[]}`,
		})
		require.Equal(t, http.StatusCreated, code)

		_, err := stack.grpcClient.RegisterNode(nodeCtx, &farmv1.RegisterNodeRequest{
			NodeInfo: &farmv1.NodeInfo{Name: "mobile-only-node", NodeType: "web"},
			Devices:  []*farmv1.DeviceDescriptor{{ExternalId: "mob-1", Platform: "mobile_web"}},
		})
		require.NoError(t, err)

		code, capsBody, _ := doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/capabilities", testConsumerToken, nil)
		require.Equal(t, http.StatusOK, code)
		var caps domain.Capabilities
		require.NoError(t, json.Unmarshal(capsBody, &caps))
		lavka := findMerchantCap(t, caps, "yandex-lavka")
		assert.False(t, lavka.Available, "web session + mobile_web slot must NOT be available")
		assert.Empty(t, lavka.Platforms)
		assert.Empty(t, lavka.CustomerTypes)
		assert.Empty(t, lavka.Regions)

		// Now add a web slot -> intersection becomes ["web"] and available=true (still excluding mobile_web).
		_, err = stack.grpcClient.RegisterNode(nodeCtx, &farmv1.RegisterNodeRequest{
			NodeInfo: &farmv1.NodeInfo{Name: "mobile-only-node", NodeType: "web"},
			Devices: []*farmv1.DeviceDescriptor{
				{ExternalId: "mob-1", Platform: "mobile_web"},
				{ExternalId: "desk-1", Platform: "web"},
			},
		})
		require.NoError(t, err)

		code, capsBody, _ = doJSONRequest(t, http.MethodGet, stack.httpSrv.URL+"/internal/v1/capabilities", testConsumerToken, nil)
		require.Equal(t, http.StatusOK, code)
		require.NoError(t, json.Unmarshal(capsBody, &caps))
		lavka = findMerchantCap(t, caps, "yandex-lavka")
		assert.True(t, lavka.Available)
		assert.Equal(t, []string{"web"}, lavka.Platforms)
		assert.Equal(t, []string{"new"}, lavka.CustomerTypes)
		assert.Equal(t, []string{"RU-MOW"}, lavka.Regions)
		assert.Equal(t, 1, lavka.HealthySessions)
		assert.Equal(t, 1, lavka.OnlineSlots)
	})

	t.Run("idempotency checks region and canonicalized basket_hint", func(t *testing.T) {
		stack := newTestStack(t)

		base := map[string]any{
			"idempotency_key": "idem-region-basket",
			"merchant_slug":   "yandex-lavka",
			"code":            "TEST500",
			"platform":        "web",
			"customer_type":   "new",
			"region":          "RU-MOW",
			"basket_hint":     map[string]any{"min_order_minor": 150000, "currency": "RUB"},
		}
		code, body1, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, base)
		require.Equal(t, http.StatusAccepted, code)

		// Same basket_hint with reversed key order -> 202 replay.
		sameCanonical := map[string]any{
			"idempotency_key": "idem-region-basket",
			"merchant_slug":   "yandex-lavka",
			"code":            "TEST500",
			"platform":        "web",
			"customer_type":   "new",
			"region":          "RU-MOW",
			"basket_hint":     map[string]any{"currency": "RUB", "min_order_minor": 150000},
		}
		code, body2, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, sameCanonical)
		require.Equal(t, http.StatusAccepted, code)
		assert.JSONEq(t, string(body1), string(body2))

		// Different region -> 409 idempotency_conflict.
		diffRegion := map[string]any{
			"idempotency_key": "idem-region-basket",
			"merchant_slug":   "yandex-lavka",
			"code":            "TEST500",
			"platform":        "web",
			"customer_type":   "new",
			"region":          "RU-SPE",
			"basket_hint":     map[string]any{"min_order_minor": 150000, "currency": "RUB"},
		}
		code, errBody, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, diffRegion)
		assert.Equal(t, http.StatusConflict, code)
		assert.Contains(t, string(errBody), `"idempotency_conflict"`)

		// Different basket_hint -> 409 idempotency_conflict.
		diffBasket := map[string]any{
			"idempotency_key": "idem-region-basket",
			"merchant_slug":   "yandex-lavka",
			"code":            "TEST500",
			"platform":        "web",
			"customer_type":   "new",
			"region":          "RU-MOW",
			"basket_hint":     map[string]any{"min_order_minor": 200000, "currency": "RUB"},
		}
		code, errBody, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, diffBasket)
		assert.Equal(t, http.StatusConflict, code)
		assert.Contains(t, string(errBody), `"idempotency_conflict"`)
	})

	t.Run("admin patch node draining blocks new leases and active restores online", func(t *testing.T) {
		stack := newTestStack(t)
		nodeCtx := stack.nodeCtx(t.Context())

		regResp, err := stack.grpcClient.RegisterNode(nodeCtx, &farmv1.RegisterNodeRequest{
			NodeInfo: &farmv1.NodeInfo{Name: "drain-node", NodeType: "web"},
			Devices:  []*farmv1.DeviceDescriptor{{ExternalId: "slot-1", Platform: "web"}},
		})
		require.NoError(t, err)

		code, _, _ := doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/admin/v1/sessions", testAdminToken, map[string]any{
			"merchant_slug": "yandex-lavka",
			"platform":      "web",
			"account_label": "drain-sess",
			"auth_state":    `{"cookies":[]}`,
		})
		require.Equal(t, http.StatusCreated, code)

		code, _, _ = doJSONRequest(t, http.MethodPost, stack.httpSrv.URL+"/internal/v1/checks", testConsumerToken, map[string]any{
			"idempotency_key": "drain-check-1",
			"merchant_slug":   "yandex-lavka",
			"code":            "DRAIN1",
			"platform":        "web",
		})
		require.Equal(t, http.StatusAccepted, code)

		// Drain node via Admin API.
		code, nodeBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/nodes/"+regResp.GetNodeId(), testAdminToken, map[string]any{
			"status": "draining",
		})
		require.Equal(t, http.StatusOK, code)
		var drained domain.Node
		require.NoError(t, json.Unmarshal(nodeBody, &drained))
		assert.Equal(t, domain.NodeStatusDraining, drained.Status)

		// Draining node must not lease new jobs.
		leaseResp, err := stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{NodeId: regResp.GetNodeId()})
		require.NoError(t, err)
		assert.False(t, leaseResp.GetHasJob())

		// Restore node via status="active" (mapped to "online") -> leasing succeeds.
		code, onlineBody, _ := doJSONRequest(t, http.MethodPatch, stack.httpSrv.URL+"/admin/v1/nodes/"+regResp.GetNodeId(), testAdminToken, map[string]any{
			"status": "active",
		})
		require.Equal(t, http.StatusOK, code)
		var restored domain.Node
		require.NoError(t, json.Unmarshal(onlineBody, &restored))
		assert.Equal(t, domain.NodeStatusOnline, restored.Status)

		leaseResp, err = stack.grpcClient.LeaseJob(nodeCtx, &farmv1.LeaseJobRequest{NodeId: regResp.GetNodeId()})
		require.NoError(t, err)
		assert.True(t, leaseResp.GetHasJob())
	})

	t.Run("concurrent first-time PUT adapter succeeds without 23505", func(t *testing.T) {
		stack := newTestStack(t)

		const workers = 6
		codesCh := make(chan int, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				statusCode, _, _ := doJSONRequest(t, http.MethodPut, stack.httpSrv.URL+"/admin/v1/adapters/samokat", testAdminToken, map[string]any{
					"display_name": "Самокат",
					"platforms":    []string{"web", "app"},
					"enabled":      true,
					"max_rps":      0.25,
				})
				codesCh <- statusCode
			})
		}
		wg.Wait()
		close(codesCh)

		for c := range codesCh {
			assert.Equal(t, http.StatusOK, c)
		}
	})
}

func findMerchantCap(t *testing.T, caps domain.Capabilities, slug string) domain.MerchantCapability {
	t.Helper()
	for i := range caps.Merchants {
		if caps.Merchants[i].MerchantSlug == slug {
			return caps.Merchants[i]
		}
	}
	t.Fatalf("merchant capability %q not found", slug)
	return domain.MerchantCapability{}
}
