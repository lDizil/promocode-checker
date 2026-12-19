import { mutationOptions } from '@tanstack/react-query'

import { createQueryKeys } from '@/common/query-keys.ts'

import { createPublicCheck } from './check.api.ts'
import type { CreatePublicCheckRequestDto, PublicCheckResponseDto } from './check.dto.ts'

const keys = createQueryKeys('check')

export function createPublicCheckMutationOptions() {
  return mutationOptions({
    mutationKey: keys.of('create'),
    // Fail fast when offline instead of pausing indefinitely with isPending=true.
    networkMode: 'always',
    mutationFn: (payload: CreatePublicCheckRequestDto): Promise<PublicCheckResponseDto> => createPublicCheck(payload),
  })
}
