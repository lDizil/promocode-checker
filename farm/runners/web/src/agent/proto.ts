import fs from 'node:fs';
import * as grpc from '@grpc/grpc-js';
import * as protoLoader from '@grpc/proto-loader';

export const PROTO_LOADER_OPTIONS: protoLoader.Options = {
  keepCase: true,
  longs: Number,
  enums: String,
  defaults: false,
  oneofs: true,
};

export interface FarmRunnerGrpcClient extends grpc.Client {
  RegisterNode(
    request: Record<string, unknown>,
    metadata: grpc.Metadata,
    options: grpc.CallOptions,
    callback: grpc.requestCallback<Record<string, unknown>>,
  ): grpc.ClientUnaryCall;
  Heartbeat(
    metadata: grpc.Metadata,
    options?: grpc.CallOptions,
  ): grpc.ClientDuplexStream<Record<string, unknown>, Record<string, unknown>>;
  LeaseJob(
    request: Record<string, unknown>,
    metadata: grpc.Metadata,
    options: grpc.CallOptions,
    callback: grpc.requestCallback<Record<string, unknown>>,
  ): grpc.ClientUnaryCall;
  ReportResult(
    request: Record<string, unknown>,
    metadata: grpc.Metadata,
    options: grpc.CallOptions,
    callback: grpc.requestCallback<Record<string, unknown>>,
  ): grpc.ClientUnaryCall;
}

export interface FarmRunnerServiceConstructor {
  new (
    address: string,
    credentials: grpc.ChannelCredentials,
    options?: grpc.ClientOptions,
  ): FarmRunnerGrpcClient;
  service: grpc.ServiceDefinition;
}

interface FarmPackageObject {
  farm?: {
    v1?: {
      FarmRunnerService?: FarmRunnerServiceConstructor;
    };
  };
}

export function loadFarmRunnerService(protoPath: string): FarmRunnerServiceConstructor {
  if (!fs.existsSync(protoPath)) {
    throw new Error(`Proto file not found at "${protoPath}". Set FARM_PROTO_PATH to override.`);
  }
  const packageDefinition = protoLoader.loadSync(protoPath, PROTO_LOADER_OPTIONS);
  const loaded = grpc.loadPackageDefinition(packageDefinition) as unknown as FarmPackageObject;
  const serviceCtor = loaded.farm?.v1?.FarmRunnerService;
  if (!serviceCtor) {
    throw new Error(`farm.v1.FarmRunnerService not found in proto file "${protoPath}"`);
  }
  return serviceCtor;
}
