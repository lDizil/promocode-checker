import { isV1Uuid } from '@/common/catalog-v1.ts'
import { ApiError, apiGet, apiSend } from '@/common/http.ts'

import {
  createPublicCheckRequestDto,
  publicCheckMerchantsResponseDto,
  publicCheckResponseDto,
  type CreatePublicCheckRequestDto,
  type PublicCheckMerchantsResponseDto,
  type PublicCheckResponseDto,
} from './check.dto.ts'

export function getPublicCheckMerchants(signal?: AbortSignal): Promise<PublicCheckMerchantsResponseDto> {
  return apiGet('/v1/checks/merchants', publicCheckMerchantsResponseDto, { signal })
}

export function createPublicCheck(input: CreatePublicCheckRequestDto): Promise<PublicCheckResponseDto> {
  const payload = createPublicCheckRequestDto.parse(input)
  return apiSend('POST', '/v1/checks', payload, publicCheckResponseDto)
}

export function getPublicCheck(id: string, signal?: AbortSignal): Promise<PublicCheckResponseDto> {
  if (!isV1Uuid(id)) {
    return Promise.reject(new ApiError(404, `/v1/checks/${id}`))
  }
  return apiGet(`/v1/checks/${encodeURIComponent(id)}`, publicCheckResponseDto, { signal })
}
