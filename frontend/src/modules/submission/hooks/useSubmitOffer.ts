import { useMutation } from '@tanstack/react-query'
import { useRef, useState } from 'react'

import { toast } from '@/common/ui/Toast/index.ts'

import { submitOfferMutationOptions, type SubmittedOffer } from '../api/submission.mutations.ts'
import { formatSubmissionError, toSubmissionRequest, type SubmissionFormValues } from '../model/schema.ts'

export interface UseSubmitOfferResult {
  submit: (values: SubmissionFormValues) => void
  pending: boolean
  rateLimited: boolean
  errorNotice: string | null
  submittedResult: SubmittedOffer | null
  reset: () => void
}

export function useSubmitOffer(): UseSubmitOfferResult {
  const [submittedResult, setSubmittedResult] = useState<SubmittedOffer | null>(null)
  const [rateLimited, setRateLimited] = useState(false)
  const [errorNotice, setErrorNotice] = useState<string | null>(null)
  const submittingRef = useRef(false)

  const mutation = useMutation({
    ...submitOfferMutationOptions(),
    onSuccess: (data) => {
      setRateLimited(false)
      setErrorNotice(null)
      setSubmittedResult(data)
    },
    onError: (error) => {
      const info = formatSubmissionError(error)
      if (info.kind === 'rate-limit') {
        setRateLimited(true)
        setErrorNotice(info.message)
        return
      }
      if (info.kind === 'queue-full') {
        setRateLimited(false)
        setErrorNotice(info.message)
        return
      }
      setRateLimited(false)
      setErrorNotice(null)
      toast.error(info.message)
    },
    onSettled: () => {
      submittingRef.current = false
    },
  })

  const submit = (values: SubmissionFormValues) => {
    if (submittingRef.current || mutation.isPending) return
    const payload = toSubmissionRequest(values)
    submittingRef.current = true
    setRateLimited(false)
    setErrorNotice(null)
    mutation.mutate(payload)
  }

  const reset = () => {
    submittingRef.current = false
    setSubmittedResult(null)
    setRateLimited(false)
    setErrorNotice(null)
    mutation.reset()
  }

  return {
    submit,
    pending: mutation.isPending,
    rateLimited,
    errorNotice,
    submittedResult,
    reset,
  }
}
