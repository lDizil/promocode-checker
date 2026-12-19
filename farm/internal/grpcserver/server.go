package grpcserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	farmv1 "github.com/lDizil/promocode-checker/farm/gen/farm/v1"
	"github.com/lDizil/promocode-checker/farm/internal/dispatcher"
	"github.com/lDizil/promocode-checker/farm/internal/domain"
	"github.com/lDizil/promocode-checker/farm/internal/storage/postgres"
)

const (
	maxGRPCRecvMsgBytes       = 32 * 1024 * 1024
	defaultHeartbeatSec int32 = 15
)

type NodeStore interface {
	RegisterNode(ctx context.Context, input domain.RegisterNodeInput) (domain.RegisterNodeResult, error)
	RecordHeartbeat(ctx context.Context, nodeID uuid.UUID, updates []domain.HeartbeatDeviceInput) (domain.HeartbeatResult, error)
}

type JobDispatcher interface {
	LeaseJob(ctx context.Context, nodeID uuid.UUID, availableSlots []string) (domain.JobLease, bool, error)
	ReportResult(ctx context.Context, input domain.ReportResultInput) (string, error)
}

var (
	_ NodeStore     = (*postgres.Store)(nil)
	_ JobDispatcher = (*dispatcher.Dispatcher)(nil)
)

type Dependencies struct {
	Store                NodeStore
	Dispatcher           JobDispatcher
	NodeToken            string
	TLS                  TLSConfig
	HeartbeatIntervalSec int32
	Logger               *slog.Logger
}

type RunnerService struct {
	farmv1.UnimplementedFarmRunnerServiceServer
	store                NodeStore
	dispatcher           JobDispatcher
	heartbeatIntervalSec int32
	now                  func() time.Time
	logger               *slog.Logger
}

func NewGRPCServer(deps Dependencies) (*grpc.Server, error) {
	if deps.Store == nil {
		return nil, errors.New("grpcserver requires a node store")
	}
	if deps.Dispatcher == nil {
		return nil, errors.New("grpcserver requires a job dispatcher")
	}
	if deps.NodeToken == "" {
		return nil, errors.New("grpcserver requires a node token")
	}
	if deps.HeartbeatIntervalSec <= 0 {
		deps.HeartbeatIntervalSec = defaultHeartbeatSec
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}

	opts := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(maxGRPCRecvMsgBytes),
		grpc.UnaryInterceptor(unaryAuthInterceptor(deps.NodeToken)),
		grpc.StreamInterceptor(streamAuthInterceptor(deps.NodeToken)),
	}
	creds, hasTLS, err := BuildServerCredentials(deps.TLS)
	if err != nil {
		return nil, err
	}
	if hasTLS {
		opts = append(opts, grpc.Creds(creds))
	}

	srv := grpc.NewServer(opts...)
	svc := &RunnerService{
		store:                deps.Store,
		dispatcher:           deps.Dispatcher,
		heartbeatIntervalSec: deps.HeartbeatIntervalSec,
		now:                  func() time.Time { return time.Now().UTC() },
		logger:               deps.Logger,
	}
	farmv1.RegisterFarmRunnerServiceServer(srv, svc)
	return srv, nil
}

func (s *RunnerService) RegisterNode(ctx context.Context, req *farmv1.RegisterNodeRequest) (*farmv1.RegisterNodeResponse, error) {
	input, err := parseRegisterNodeRequest(req)
	if err != nil {
		return nil, mapGRPCError(ctx, s.logger, "RegisterNode", err)
	}

	res, err := s.store.RegisterNode(ctx, input)
	if err != nil {
		return nil, mapGRPCError(ctx, s.logger, "RegisterNode", err)
	}

	devices := make([]*farmv1.RegisteredDevice, 0, len(res.Devices))
	for i := range res.Devices {
		dev := &res.Devices[i]
		devices = append(devices, &farmv1.RegisteredDevice{
			DeviceId:       dev.ID.String(),
			ExternalId:     dev.ExternalID,
			RotationStatus: dev.RotationStatus,
		})
	}
	return &farmv1.RegisterNodeResponse{
		NodeId:               res.Node.ID.String(),
		Status:               res.Node.Status,
		HeartbeatIntervalSec: s.heartbeatIntervalSec,
		Devices:              devices,
	}, nil
}

func (s *RunnerService) Heartbeat(stream grpc.BidiStreamingServer[farmv1.HeartbeatRequest, farmv1.HeartbeatResponse]) error {
	ctx := stream.Context()
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}

		nodeID, updates, parseErr := parseHeartbeatRequest(req)
		if parseErr != nil {
			return mapGRPCError(ctx, s.logger, "Heartbeat", parseErr)
		}

		res, err := s.store.RecordHeartbeat(ctx, nodeID, updates)
		if err != nil {
			return mapGRPCError(ctx, s.logger, "Heartbeat", err)
		}

		directives := make([]*farmv1.DeviceDirective, 0, len(res.Devices))
		for i := range res.Devices {
			dev := &res.Devices[i]
			directives = append(directives, &farmv1.DeviceDirective{
				ExternalId:     dev.ExternalID,
				RotationStatus: dev.RotationStatus,
			})
		}

		if err := stream.Send(&farmv1.HeartbeatResponse{
			NodeStatus:   res.NodeStatus,
			Directives:   directives,
			ServerUnixMs: s.now().UnixMilli(),
		}); err != nil {
			return err
		}
	}
}

func (s *RunnerService) LeaseJob(ctx context.Context, req *farmv1.LeaseJobRequest) (*farmv1.LeaseJobResponse, error) {
	nodeID, err := uuid.Parse(strings.TrimSpace(req.GetNodeId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid node_id UUID")
	}

	lease, leased, err := s.dispatcher.LeaseJob(ctx, nodeID, req.GetAvailableSlots())
	if err != nil {
		return nil, mapGRPCError(ctx, s.logger, "LeaseJob", err)
	}
	if !leased {
		return &farmv1.LeaseJobResponse{HasJob: false}, nil
	}

	return &farmv1.LeaseJobResponse{
		HasJob: true,
		Job: &farmv1.FarmJobLease{
			JobId:              lease.JobID.String(),
			MerchantSlug:       lease.MerchantSlug,
			Code:               lease.Code,
			Platform:           lease.Platform,
			CustomerType:       lease.CustomerType,
			Region:             lease.Region,
			BasketHintJson:     lease.BasketHintJSON,
			TimeoutSec:         lease.TimeoutSec,
			SessionId:          lease.SessionID.String(),
			AuthStateJson:      lease.AuthStateJSON,
			ProxyUrl:           lease.ProxyURL,
			DeviceExternalId:   lease.DeviceExternalID,
			LeaseExpiresUnixMs: lease.LeaseExpiresAt.UTC().UnixMilli(),
		},
	}, nil
}

func (s *RunnerService) ReportResult(ctx context.Context, req *farmv1.ReportResultRequest) (*farmv1.ReportResultResponse, error) {
	input, err := parseReportResultRequest(req)
	if err != nil {
		return nil, mapGRPCError(ctx, s.logger, "ReportResult", err)
	}

	jobStatus, err := s.dispatcher.ReportResult(ctx, input)
	if err != nil {
		return nil, mapGRPCError(ctx, s.logger, "ReportResult", err)
	}
	return &farmv1.ReportResultResponse{
		Accepted:  true,
		JobStatus: jobStatus,
	}, nil
}

func parseRegisterNodeRequest(req *farmv1.RegisterNodeRequest) (domain.RegisterNodeInput, error) {
	info := req.GetNodeInfo()
	if info == nil {
		return domain.RegisterNodeInput{}, domain.InvalidInput("node_info is required")
	}
	name := strings.TrimSpace(info.GetName())
	if name == "" || len(name) > 128 {
		return domain.RegisterNodeInput{}, domain.InvalidInput("node_info.name is required")
	}
	nodeType := strings.TrimSpace(info.GetNodeType())
	if !domain.IsValidNodeType(nodeType) {
		return domain.RegisterNodeInput{}, domain.InvalidInput("node_info.node_type must be web or android")
	}

	metaBytes := json.RawMessage(`{}`)
	if len(info.GetMetadata()) > 0 {
		raw, err := json.Marshal(info.GetMetadata())
		if err != nil {
			return domain.RegisterNodeInput{}, domain.InvalidInput("invalid node metadata")
		}
		metaBytes = raw
	}

	devices := make([]domain.RegisterDeviceInput, 0, len(req.GetDevices()))
	for _, dev := range req.GetDevices() {
		extID := strings.TrimSpace(dev.GetExternalId())
		if extID == "" || len(extID) > 128 {
			return domain.RegisterNodeInput{}, domain.InvalidInput("device external_id is required")
		}
		platform := strings.TrimSpace(dev.GetPlatform())
		if !domain.IsValidPlatform(platform) {
			return domain.RegisterNodeInput{}, domain.InvalidInput("device %q has invalid platform %q", extID, platform)
		}
		devices = append(devices, domain.RegisterDeviceInput{
			ExternalID:    extID,
			Platform:      platform,
			IsPhysical:    dev.GetIsPhysical(),
			OSVersion:     strings.TrimSpace(dev.GetOsVersion()),
			InstalledApps: dev.GetInstalledApps(),
		})
	}

	return domain.RegisterNodeInput{
		Name:     name,
		NodeType: nodeType,
		Version:  strings.TrimSpace(info.GetVersion()),
		Metadata: metaBytes,
		Devices:  devices,
	}, nil
}

func parseHeartbeatRequest(req *farmv1.HeartbeatRequest) (uuid.UUID, []domain.HeartbeatDeviceInput, error) {
	nodeID, err := uuid.Parse(strings.TrimSpace(req.GetNodeId()))
	if err != nil {
		return uuid.Nil, nil, domain.InvalidInput("invalid node_id UUID")
	}
	updates := make([]domain.HeartbeatDeviceInput, 0, len(req.GetDevices()))
	for _, d := range req.GetDevices() {
		extID := strings.TrimSpace(d.GetExternalId())
		if extID == "" {
			return uuid.Nil, nil, domain.InvalidInput("device external_id is required")
		}
		slotStatus := strings.TrimSpace(d.GetSlotStatus())
		if !domain.IsValidSlotStatus(slotStatus) {
			return uuid.Nil, nil, domain.InvalidInput("invalid slot_status %q for device %q", slotStatus, extID)
		}
		var battery *int32
		if d.BatteryPct != nil {
			b := d.GetBatteryPct()
			if b < 0 || b > 100 {
				return uuid.Nil, nil, domain.InvalidInput("battery_pct must be between 0 and 100")
			}
			battery = &b
		}
		var temp *float32
		if d.TempC != nil {
			t := d.GetTempC()
			temp = &t
		}
		updates = append(updates, domain.HeartbeatDeviceInput{
			ExternalID: extID,
			SlotStatus: slotStatus,
			BatteryPct: battery,
			TempC:      temp,
		})
	}
	return nodeID, updates, nil
}

func parseReportResultRequest(req *farmv1.ReportResultRequest) (domain.ReportResultInput, error) {
	nodeID, err := uuid.Parse(strings.TrimSpace(req.GetNodeId()))
	if err != nil {
		return domain.ReportResultInput{}, domain.InvalidInput("invalid node_id UUID")
	}
	jobID, err := uuid.Parse(strings.TrimSpace(req.GetJobId()))
	if err != nil {
		return domain.ReportResultInput{}, domain.InvalidInput("invalid job_id UUID")
	}

	artifacts := make([]domain.ArtifactUpload, 0, len(req.GetArtifacts()))
	for _, a := range req.GetArtifacts() {
		var meta json.RawMessage
		if trimmed := strings.TrimSpace(a.GetMetaJson()); trimmed != "" {
			meta = json.RawMessage(trimmed)
		}
		artifacts = append(artifacts, domain.ArtifactUpload{
			Kind:        strings.TrimSpace(a.GetKind()),
			ContentType: strings.TrimSpace(a.GetContentType()),
			Data:        a.GetData(),
			MetaJSON:    meta,
		})
	}

	return domain.ReportResultInput{
		NodeID:                nodeID,
		JobID:                 jobID,
		Outcome:               strings.TrimSpace(req.GetOutcome()),
		DiscountMinor:         req.DiscountMinor,
		Currency:              optStringPtr(req.GetCurrency()),
		DiscountPercent:       req.DiscountPercent,
		AppliedConditionsNote: optStringPtr(req.GetAppliedConditionsNote()),
		RejectReason:          optStringPtr(req.GetRejectReason()),
		RawReason:             optStringPtr(req.GetRawReason()),
		InconclusiveReason:    optStringPtr(req.GetInconclusiveReason()),
		SessionHealth:         strings.TrimSpace(req.GetSessionHealth()),
		Artifacts:             artifacts,
	}, nil
}

func optStringPtr(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func mapGRPCError(ctx context.Context, logger *slog.Logger, method string, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, "resource not found")
	case errors.Is(err, domain.ErrLeaseMismatch):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, domain.ErrConflict):
		return status.Error(codes.AlreadyExists, "resource conflict")
	default:
		logger.ErrorContext(ctx, "grpc request failed", "method", method, "error", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
